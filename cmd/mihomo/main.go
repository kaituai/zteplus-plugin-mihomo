package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/firewall"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
)

// Default ports (must stay aligned with manifest.json network hooks).
const (
	DefaultHTTPPort       = 17890 // loopback-only mixed listener for companion benchmark & fetcher
	DefaultRedirPort      = 7892  // manifest.network.redirect_tcp_port
	DefaultDNSPort        = 1058  // manifest.network.dns_port (loopback 127.0.0.1)
	DefaultControllerPort = 19097
	DefaultWebUIPort      = 9119 // loopback 127.0.0.1 (served exclusively via ZTEPlus reverse proxy)
)

type App struct {
	mu             sync.RWMutex
	configDir      string
	dataDir        string
	runDir         string
	pkgDir         string
	upstream       string
	hostDNSPort    int
	secret         string
	httpPort       int
	subFetchPort   int
	redirPort      int
	dnsPort        int
	ctlPort        int
	webPort        int
	lanIP          string
	lanBridge      string
	bundledCoreVer string

	settings config.Settings

	mihomoPath    string
	mihomoCmd     *exec.Cmd
	mihomoMu      sync.Mutex
	coreSwapMu    sync.Mutex
	supOnce       sync.Once
	rootCtx       context.Context
	standbyMu     sync.Mutex
	standby       *standbyHolder
	wakeCh        chan struct{}
	applyMu       sync.Mutex
	subRefreshMu  sync.Mutex
	plannedReload atomic.Bool

	client      *engine.Client
	fw          *firewall.Manager
	notify      *Notifier
	logBuf      *LogBuffer
	connRates   *rateTracker
	bwAutoJob   bandwidthAutoJob
	poolHealth  poolHealthJob
	benchSlotMu sync.Mutex
	benchJob    benchJob
	exitJob     exitJob
}

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--core-unpack" {
		os.Exit(runCoreUnpackHelper(os.Args[2:]))
	}
	runMainApp()
}

func runMainApp() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[mihomo] ")

	exeDir := ""
	if p, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(p)
	}
	pkgDir := getenv("RPKG_PKG_DIR", filepath.Clean(filepath.Join(exeDir, "..")))
	configDir := getenv("RPKG_CONFIG_DIR", filepath.Join(pkgDir, "config"))
	dataDir := getenv("RPKG_DATA_DIR", filepath.Join(pkgDir, "data"))
	runDir := getenv("RPKG_RUNTIME_DIR", "/var/run/zteplus/rpkg-v1/mihomo")
	webPort := envInt("RPKG_ADMIN_PORT", DefaultWebUIPort)

	s, err := config.Load(configDir, dataDir)
	if err != nil {
		log.Printf("load settings warning: %v (using defaults)", err)
		s = config.Default()
	}
	// Safety on cold start: avoid `global` mode during host readiness probes.
	if s.CoreMode == config.CoreModeGlobal {
		log.Printf("cold-start guard: resetting saved core_mode=global to rule for safe host readiness probes")
		s.CoreMode = config.CoreModeRule
	}

	corePath := strings.TrimSpace(os.Getenv("MIHOMO_BIN"))
	if corePath == "" {
		coreDir := strings.TrimSpace(os.Getenv("MIHOMO_CORE_DIR"))
		if coreDir == "" {
			coreDir = "/var/tmp/zteplus-mihomo-core"
		}
		corePath = filepath.Join(coreDir, "mihomo")
	}
	a := &App{
		configDir:      configDir,
		dataDir:        dataDir,
		runDir:         runDir,
		pkgDir:         pkgDir,
		upstream:       strings.TrimSpace(os.Getenv("RPKG_UPSTREAM_DNS")),
		hostDNSPort:    envInt("RPKG_DNS_PORT", 0),
		secret:         randomHex(16),
		httpPort:       DefaultHTTPPort,
		subFetchPort:   envInt("MIHOMO_SUB_FETCH_PORT", engine.DefaultSubFetchPort),
		redirPort:      envInt("MIHOMO_REDIR_PORT", DefaultRedirPort),
		dnsPort:        envInt("MIHOMO_DNS_PORT", DefaultDNSPort),
		ctlPort:        DefaultControllerPort,
		webPort:        webPort,
		lanIP:          getenv("RPKG_LAN_IP", "192.168.5.1"),
		lanBridge:      getenv("RPKG_LAN_BRIDGE", "br0"),
		bundledCoreVer: getenv("MIHOMO_BUNDLED_VERSION", ""),
		settings:       s,
		mihomoPath:     corePath,
	}
	a.client = engine.NewClient(a.ctlPort, a.secret)
	a.fw = &firewall.Manager{LanIface: a.lanBridge, RedirPort: a.redirPort}
	a.notify = NewNotifier()
	a.logBuf = NewLogBuffer(400)
	a.connRates = newRateTracker()
	a.wakeCh = make(chan struct{}, 1)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	a.rootCtx = ctx

	if err := os.MkdirAll(a.dataDir, 0o755); err != nil {
		log.Fatalf("mkdir data dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(a.runDir, "core-data", "providers"), 0o755); err != nil {
		log.Fatalf("mkdir mihomo tmpfs data dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(a.runDir, "core-data", "rule-providers"), 0o755); err != nil {
		log.Fatalf("mkdir rule-providers tmpfs dir: %v", err)
	}
	// Restore tmpfs caches before generating initial config.yaml so file-based subscriptions and MRS sets are ready.
	a.restoreProviderCacheToTmpfs()
	a.restoreRuleProvidersFromCache()
	a.loadProbeCaches()
	_ = os.WriteFile(filepath.Join(a.runDir, "mihomo.pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)

	if fi, err := os.Stat(a.getMihomoPath()); err == nil && fi.Size() > 10*1024*1024 {
		a.reapStaleMihomo()
	}

	if _, comp, err := a.writeConfigFile(); err != nil {
		log.Printf("initial write config.yaml failed: %v", err)
	} else {
		a.reconcileFirewall(ctx, comp)
	}
	a.saveCurrentSettings()

	bootstrapTarget := strings.TrimSpace(os.Getenv("MIHOMO_BOOTSTRAP_CORE"))
	if bootstrapTarget != "" {
		// Ensure companion's active mihomoPath points to the bootstrap target so supervisor starts it once downloaded.
		a.setMihomoPath(bootstrapTarget)
	}
	coreMissing := false
	if fi, err := os.Stat(a.getMihomoPath()); err != nil || fi.Size() < 10*1024*1024 {
		coreMissing = true
	}
	if coreMissing && bootstrapTarget != "" {
		log.Printf("mihomo core not yet present (slim package mode), binding standby readiness ports and downloading to %s in background", bootstrapTarget)
		// Bind standby TCP/DNS sockets immediately so ZTEPlus 30s port readiness probe passes within 1s.
		a.standbyMu.Lock()
		if a.standby == nil {
			a.standby = startStandbyListeners(a.redirPort, a.dnsPort, a.lanIP)
		}
		a.standbyMu.Unlock()
		go func() {
			<-ctx.Done()
			a.stopStandbyListeners()
		}()
	} else {
		// Even for full bundle (UPX binary self-extracts in ~5s), hold readiness sockets until core binds,
		// and stop them cleanly right before mihomo exec.
		a.standbyMu.Lock()
		if a.standby == nil {
			a.standby = startStandbyListeners(a.redirPort, a.dnsPort, a.lanIP)
		}
		a.standbyMu.Unlock()
		a.startSupervisor()
	}
	go a.runSubscriptionScheduler(ctx)
	go a.runMainNodeMonitor(ctx)
	go a.runBandwidthAutoLoop(ctx)

	mux := a.routes()
	// Bind Web UI strictly to 127.0.0.1 (accessed via ZTEPlus host reverse proxy with auth & CSRF protection).
	srv := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", a.webPort),
		Handler:           a.guardMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	if coreMissing && bootstrapTarget != "" {
		go a.bootstrapCoreOnDemand(ctx, bootstrapTarget)
	}

	go func() {
		<-ctx.Done()
		a.stopStandbyListeners()
	}()

	log.Printf("companion web UI listening on 127.0.0.1:%d (LAN_IP=%s BR=%s), mihomo dns=127.0.0.1:%d redir=%d",
		a.webPort, a.lanIP, a.lanBridge, a.dnsPort, a.redirPort)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("web server exited: %v", err)
		stop()
	}
	a.stopMihomo()
	a.fw.Cleanup(context.Background())
	log.Printf("mihomo companion stopped cleanly")
}

func (a *App) guardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil {
			ip := net.ParseIP(host)
			if ip != nil && !(ip.IsLoopback() || ip.IsPrivate()) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/rpkg-ui/mihomo") {
			rest := strings.TrimPrefix(r.URL.Path, "/api/v1/rpkg-ui/mihomo")
			if rest == "" {
				http.Redirect(w, r, "/api/v1/rpkg-ui/mihomo/", http.StatusMovedPermanently)
				return
			}
			r.URL.Path = rest
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

func (a *App) getMihomoPath() string {
	a.mihomoMu.Lock()
	defer a.mihomoMu.Unlock()
	return a.mihomoPath
}

func (a *App) setMihomoPath(p string) {
	a.mihomoMu.Lock()
	a.mihomoPath = p
	a.mihomoMu.Unlock()
}

func (a *App) requestFastCoreRestart() {
	a.plannedReload.Store(true)
	select {
	case a.wakeCh <- struct{}{}:
	default:
	}
	a.mihomoMu.Lock()
	cmd := a.mihomoCmd
	a.mihomoMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (a *App) stopCoreAndWait() {
	a.plannedReload.Store(true)
	a.mihomoMu.Lock()
	cmd := a.mihomoCmd
	a.mihomoMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	for i := 0; i < 30; i++ {
		a.mihomoMu.Lock()
		alive := a.mihomoCmd != nil
		a.mihomoMu.Unlock()
		if !alive {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func (a *App) stopStandbyListeners() {
	a.standbyMu.Lock()
	s := a.standby
	a.standby = nil
	a.standbyMu.Unlock()
	if s != nil {
		s.Stop()
	}
}

// startSupervisor launches the single mihomo supervisor loop at most once per process lifetime.
func (a *App) startSupervisor() {
	a.supOnce.Do(func() {
		ctx := a.rootCtx
		if ctx == nil {
			ctx = context.Background()
		}
		go a.superviseMihomo(ctx)
	})
	select {
	case a.wakeCh <- struct{}{}:
	default:
	}
}

func (a *App) superviseMihomo(ctx context.Context) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		// Wait if a core binary swap is currently replacing the ELF on tmpfs.
		a.coreSwapMu.Lock()
		a.coreSwapMu.Unlock()
		a.stopStandbyListeners()

		_ = os.MkdirAll(filepath.Join(a.runDir, "core-data", "providers"), 0o755)
		_ = os.MkdirAll(filepath.Join(a.runDir, "core-data", "rule-providers"), 0o755)
		if _, err := os.Stat(filepath.Join(a.runDir, "config.yaml")); err != nil {
			_, _, _ = a.writeConfigFile()
		}
		args := []string{
			"-d", filepath.Join(a.runDir, "core-data"),
			"-f", filepath.Join(a.runDir, "config.yaml"),
		}
		cmd := exec.CommandContext(ctx, a.getMihomoPath(), args...)
		// Companion keeps 12MiB GOMEMLIMIT; lean uncompressed mihomo core defaults to 64MiB soft heap limit inside 192MiB cgroup.
		cmd.Env = replaceEnv(os.Environ(), "GOMEMLIMIT", getenv("MIHOMO_CORE_GOMEMLIMIT", "64MiB"))
		cmd.Stdout = io.MultiWriter(os.Stdout, a.logBuf)
		cmd.Stderr = io.MultiWriter(os.Stderr, a.logBuf)
		cmd.SysProcAttr = sysProcAttr()

		startedAt := time.Now()
		if err := cmd.Start(); err != nil {
			if a.plannedReload.Swap(false) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(300 * time.Millisecond):
				case <-a.wakeCh:
				}
				continue
			}
			log.Printf("start mihomo failed: %v (retry in %s)", err, backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			case <-a.wakeCh:
				backoff = 2 * time.Second
			}
			if backoff < 20*time.Second {
				backoff *= 2
			}
			continue
		}
		a.mihomoMu.Lock()
		a.mihomoCmd = cmd
		a.mihomoMu.Unlock()
		_ = os.WriteFile(filepath.Join(a.runDir, "mihomo.pid"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
		log.Printf("mihomo started (pid=%d)", cmd.Process.Pid)

		// Capture bundled core version on first successful startup.
		go func() {
			for i := 0; i < 15; i++ {
				time.Sleep(1 * time.Second)
				vCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				ver, err := a.client.CoreVersion(vCtx)
				cancel()
				if err == nil && ver != "" {
					a.mu.Lock()
					if a.bundledCoreVer == "" {
						a.bundledCoreVer = ver
					}
					a.mu.Unlock()
					// Sync initial GLOBAL group selection if needed & persist downloaded MRS into tmpfs cache.
					a.syncRuleProvidersToCache()
					return
				}
			}
		}()

		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()

		select {
		case <-ctx.Done():
			terminateProcess(cmd.Process.Pid)
			select {
			case <-done:
			case <-time.After(4 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			return
		case err := <-done:
			a.mihomoMu.Lock()
			a.mihomoCmd = nil
			a.mihomoMu.Unlock()

			// Reset backoff after a planned restart (hot core upgrade) or stable run (>= 30s).
			planned := a.plannedReload.Swap(false)
			uptime := time.Since(startedAt)
			if planned {
				backoff = 2 * time.Second
				log.Printf("mihomo stopped for planned reload; restarting immediately")
				continue
			}
			if uptime >= 30*time.Second {
				backoff = 2 * time.Second
			}
			log.Printf("mihomo exited unexpectedly after %s: %v (restarting in %s)", uptime.Round(time.Second), err, backoff)
			a.notifyIf("core_crash", "mihomo-core-crash", "mihomo 内核异常退出已自动拉起",
				fmt.Sprintf("mihomo 运行 %s 后异常退出（%v），伴侣进程将在 %s 后自动拉起。", uptime.Round(time.Second), err, backoff),
				"error", 10*time.Minute)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}
}

func (a *App) stopMihomo() {
	a.mihomoMu.Lock()
	cmd := a.mihomoCmd
	a.mihomoMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		terminateProcess(cmd.Process.Pid)
	}
}

func (a *App) reconcileFirewall(ctx context.Context, comp rules.CompileOutput) {
	a.mu.RLock()
	coreMode := a.settings.CoreMode
	rejectQuic := a.settings.RejectQUIC
	lanEnabled := a.settings.LANProxyEnabled
	lanPort := a.settings.LANProxyPort
	a.mu.RUnlock()

	a.reconcileLANProxyGuard(ctx, lanEnabled, lanPort)
	a.fw.RedirPort = a.redirPort
	// When master switch is OFF (direct mode), also turn off QUIC rejection and custom CIDR redirects -> 100% FFE direct.
	if coreMode == config.CoreModeDirect {
		a.fw.RejectQUIC = false
		a.fw.Cleanup(ctx)
		return
	}
	a.fw.RejectQUIC = rejectQuic
	if err := a.fw.Apply(ctx, comp.ProxyIPCIDRs, comp.DirectIPCIDRs, comp.ProxySrcCIDRs, comp.DirectSrcCIDRs, comp.ExemptSrcCIDRs); err != nil {
		log.Printf("iptables apply warning: %v", err)
	}
}

// reconcileLANProxyGuard maintains ZTEPLUS_PLUG_MIHOMO_MIX on INPUT so the optional LAN mixed
// listener is reachable ONLY from loopback and LAN bridge (never WAN/other interfaces), and fully
// DROP-blocked on all interfaces when disabled.
func (a *App) reconcileLANProxyGuard(ctx context.Context, enabled bool, port int) {
	if port < 1024 || port > 65535 {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	const chain = "ZTEPLUS_PLUG_MIHOMO_MIX"
	runIpt := func(args ...string) bool {
		c, cCancel := context.WithTimeout(cctx, 3*time.Second)
		defer cCancel()
		return exec.CommandContext(c, "iptables", args...).Run() == nil
	}
	for i := 0; i < 16; i++ {
		if !runIpt("-t", "filter", "-D", "INPUT", "-j", chain) {
			break
		}
	}
	_ = runIpt("-t", "filter", "-F", chain)
	_ = runIpt("-t", "filter", "-X", chain)
	if !runIpt("-t", "filter", "-N", chain) {
		return
	}
	runIpt("-t", "filter", "-A", chain, "-i", "lo", "-p", "tcp", "--dport", strconv.Itoa(port), "-j", "ACCEPT")
	if enabled && a.lanBridge != "" {
		runIpt("-t", "filter", "-A", chain, "-i", a.lanBridge, "-p", "tcp", "--dport", strconv.Itoa(port), "-j", "ACCEPT")
	}
	// DROP both tcp and udp packets to this port arriving on non-LAN interfaces or when disabled.
	runIpt("-t", "filter", "-A", chain, "-p", "tcp", "--dport", strconv.Itoa(port), "-j", "DROP")
	runIpt("-t", "filter", "-A", chain, "-p", "udp", "--dport", strconv.Itoa(port), "-j", "DROP")
	runIpt("-t", "filter", "-I", "INPUT", "1", "-j", chain)
}

// writeConfigFile renders config.yaml and writes atomically into runDir.
func (a *App) writeConfigFile() ([]byte, rules.CompileOutput, error) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	_, manualOrdered, _ := parseManualNodes(s.ManualNodes)

	materialized := a.materializePoolProxies()
	referenced := map[string]bool{}
	for gi := range s.Groups {
		// Copy Proxies slice before appending so we never mutate a.settings backing arrays.
		s.Groups[gi].Proxies = append([]string(nil), s.Groups[gi].Proxies...)
	}
	for _, cs := range s.ChainProxies {
		if !cs.Enabled {
			continue
		}
		landing, ok := materialized[cs.Landing]
		if !ok {
			continue
		}
		cp := cloneNodeMap(landing)
		cp["name"] = cs.Name
		cp["dialer-proxy"] = cs.Front
		materialized[cs.Name] = cp
		referenced[cs.Name] = true
		// If Front is also a concrete pool node, ensure it exists in top-level proxies too.
		if materialized[cs.Front] != nil {
			referenced[cs.Front] = true
		}
		for gi := range s.Groups {
			for _, gn := range cs.Groups {
				if s.Groups[gi].Name == gn {
					s.Groups[gi].Proxies = appendStrOnce(s.Groups[gi].Proxies, cs.Name)
				}
			}
		}
	}
	for _, g := range s.Groups {
		for _, m := range g.Proxies {
			referenced[m] = true
		}
	}
	extra := map[string]nodes.Proxy{}
	// Register ALL materialized pool nodes under their canonical pool display key in top-level `proxies`.
	// Why: subscription nodes referenced only via group `use:` live inside provider objects under their RAW names,
	// whereas the pool UI displays unique `Key` labels (e.g. renamed on collision). Registering every pool key at
	// top-level ensures `GET /proxies/{poolKey}/delay` always finds the exact node in tunnel.Proxies() and never 404s.
	// (mihomo's top-level proxies map is separate from provider inner maps, so raw names never collide with Keys.)
	reservedTopNames := map[string]bool{
		"DIRECT": true, "REJECT": true, "GLOBAL": true, "SUB-UPDATE": true, engine.GroupSpeedBench: true,
	}
	for _, gs := range s.Groups {
		reservedTopNames[gs.Name] = true
	}
	for name, p := range materialized {
		if name == "" || reservedTopNames[name] {
			continue
		}
		extra[name] = cloneNodeMap(p)
	}
	opts := engine.BuildOptions{
		ExtraProxies:   extra,
		ReadyFileSubs:  a.readySubProviderIDs(s.SubProviders),
		HostDNSPort:    a.hostDNSPort,
		LANIP:          a.lanIP,
		SubFetchPort:   a.subFetchPort,
		SubUpdateGroup: s.SubUpdateGroup,
	}
	yamlBytes, comp, err := engine.BuildMihomoConfigWithOptions(s, manualOrdered, a.upstream, a.httpPort, a.redirPort, a.dnsPort, a.ctlPort, a.secret, opts)
	if err != nil {
		return nil, rules.CompileOutput{}, err
	}
	cfgPath := filepath.Join(a.runDir, "config.yaml")
	tmpPath := cfgPath + ".tmp"
	if err := os.WriteFile(tmpPath, yamlBytes, 0o600); err != nil {
		return nil, rules.CompileOutput{}, err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		return nil, rules.CompileOutput{}, err
	}
	return yamlBytes, comp, nil
}

// applyEngine writes config, reconciles iptables, hot-reloads mihomo, and syncs tmpfs rule cache.
func (a *App) waitCoreReady(ctx context.Context, maxWait time.Duration) bool {
	waitCtx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	for {
		if err := a.client.Ping(waitCtx); err == nil {
			return true
		}
		select {
		case <-waitCtx.Done():
			return false
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (a *App) applyEngine(ctx context.Context) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()

	yamlBytes, comp, err := a.writeConfigFile()
	if err != nil {
		return err
	}
	a.reconcileFirewall(ctx, comp)

	// Initial readiness check: allow mihomo up to 20s (covers first boot & restart backoff).
	if !a.waitCoreReady(ctx, 20*time.Second) {
		return fmt.Errorf("mihomo 内核当前未就绪（控制器 127.0.0.1:%d 未响应），请稍候内核启动完成后重试", a.ctlPort)
	}

	var reloadErr error
	for attempt := 0; attempt < 5; attempt++ {
		reloadErr = a.client.ReloadConfig(ctx, yamlBytes, true)
		if reloadErr == nil {
			a.mu.RLock()
			mode := a.settings.CoreMode
			a.mu.RUnlock()
			if mode == config.CoreModeGlobal {
				_ = a.client.SelectProxy(ctx, "GLOBAL", "PROXY")
			}
			go func() {
				time.Sleep(1500 * time.Millisecond)
				a.syncRuleProvidersToCache()
			}()
			return nil
		}

		// Reload failed (commonly connection refused / EOF when core restarts or reloads slowly):
		// ALWAYS re-verify controller readiness before the next PUT instead of blindly retrying a dead socket.
		if ctx.Err() != nil {
			return fmt.Errorf("hot reload config: %w", reloadErr)
		}
		backoff := time.Duration(2+attempt*2) * time.Second
		if attempt < 4 && !a.waitCoreReady(ctx, backoff) {
			continue
		}
	}
	return fmt.Errorf("热重载配置未生效（内核多次未响应控制器，可能正在重启恢复中，请 10 秒后重试或到「警告通知」查看内核日志）：%w", reloadErr)
}

func saveSettingsOnly(s config.Settings) error {
	return config.SaveUser(getenv("RPKG_DATA_DIR", "/tmp"), s)
}

func (a *App) saveCurrentSettings() {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	if err := config.SaveUser(a.dataDir, s); err != nil {
		log.Printf("save user settings error: %v", err)
	}
}

func replaceEnv(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			out = append(out, prefix+val)
			found = true
		} else {
			out = append(out, kv)
		}
	}
	if !found {
		out = append(out, prefix+val)
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func getenv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}
