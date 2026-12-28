package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// notifyEnabledFor checks the user's configured notification switches without holding locks across I/O.
func (a *App) notifyEnabledFor(kind string) bool {
	a.mu.RLock()
	np := a.settings.Notify
	a.mu.RUnlock()
	switch kind {
	case "core_crash":
		return np.CoreCrash
	case "sub_failure":
		return np.SubFailure
	case "core_upgrade":
		return np.CoreUpgrade
	case "main_node_down":
		return np.MainNodeDown
	default:
		return true
	}
}

func (a *App) notifyIf(kind, key, title, msg, level string, cooldown time.Duration) {
	if !a.notifyEnabledFor(kind) {
		return
	}
	a.notify.Send(key, title, msg, level, cooldown)
}

func (a *App) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	if !a.notify.Enabled() {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("未检测到宿主通知中心通道（请先在 ZTEPlus 面板设置通知中心）"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	err := a.notify.SendSync(ctx, "mihomo-test",
		"mihomo 通知通道测试",
		"这是一条来自 mihomo 智能分流代理插件的测试消息，宿主通知中心推送正常。",
		"info")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "测试通知已推送至 ZTEPlus 宿主通知中心"})
}

// runMainNodeMonitor watches the active effective outbound node of PROXY and pushes alerts ONLY on
// genuine sustained state transitions (3 consecutive failed probes -> down; next success -> recovered).
func (a *App) runMainNodeMonitor(ctx context.Context) {
	// Let mihomo boot and run its initial health checks first.
	select {
	case <-ctx.Done():
		return
	case <-time.After(90 * time.Second):
	}

	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()

	consecFails := 0
	isDown := false
	downNode := ""

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !a.notify.Enabled() || !a.notifyEnabledFor("main_node_down") {
				consecFails = 0
				isDown = false
				continue
			}
			a.mu.RLock()
			mode := a.settings.CoreMode
			testURL := a.settings.DelayTestURL
			a.mu.RUnlock()
			if mode == config.CoreModeDirect {
				consecFails = 0
				isDown = false
				continue
			}
			upgState.mu.Lock()
			upgrading := upgState.Running
			upgState.mu.Unlock()
			if upgrading {
				continue
			}

			probeCtx, cancel := context.WithTimeout(ctx, 16*time.Second)
			mainNow, err := a.client.GetGroupNow(probeCtx, "PROXY")
			if err != nil || mainNow == "" {
				cancel()
				continue
			}
			effNode := resolveChainNow(probeCtx, a.client, mainNow, map[string]bool{})
			if effNode == "" || effNode == "DIRECT" || effNode == "REJECT" {
				cancel()
				consecFails = 0
				isDown = false
				continue
			}

			delay, derr := a.client.ProxyDelay(probeCtx, effNode, testURL, 5000)
			if derr != nil || delay <= 0 {
				// Quick confirmation retry after 4s to ignore single transient drops.
				select {
				case <-probeCtx.Done():
				case <-time.After(4 * time.Second):
					delay, derr = a.client.ProxyDelay(probeCtx, effNode, testURL, 5000)
				}
			}
			cancel()

			if derr == nil && delay > 0 {
				if isDown {
					log.Printf("[monitor] main exit node %s recovered (%dms)", effNode, delay)
					a.notifyIf("main_node_down", "mihomo-node-recover",
						"mihomo 主出口节点已恢复",
						fmt.Sprintf("当前主出口节点「%s」已恢复正常连通（延迟 %dms）。", effNode, delay),
						"info", 5*time.Minute)
				}
				consecFails = 0
				isDown = false
				downNode = ""
				continue
			}

			consecFails++
			log.Printf("[monitor] main exit node %s unreachable (count=%d)", effNode, consecFails)
			if consecFails >= 3 && (!isDown || downNode != effNode) {
				isDown = true
				downNode = effNode
				a.notifyIf("main_node_down", "mihomo-node-down",
					"mihomo 主出口节点不可用",
					fmt.Sprintf("当前主出口节点「%s」已连续 %d 次连通性检测超时，请检查线路或在面板切换备用节点。", effNode, consecFails),
					"error", 30*time.Minute)
			}
		}
	}
}
