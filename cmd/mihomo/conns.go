package main

import (
	"context"
	"encoding/json"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
)

func connSummary(ctx context.Context, c *engine.Client) (proxyConns, directConns int, totalDown int64) {
	raw, err := c.ConnectionsRaw(ctx)
	if err != nil {
		return 0, 0, 0
	}
	var doc struct {
		Connections []struct {
			Download  int64    `json:"download"`
			Chains    []string `json:"chains"`
			Metadata  struct {
				Host string `json:"host"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, 0, 0
	}
	for _, cn := range doc.Connections {
		totalDown += cn.Download
		// mihomo chains list is [proxy, ..., group]; DIRECT means last chain element is DIRECT (and not outbound via PROXY).
		isDirect := len(cn.Chains) > 0 && cn.Chains[0] == "DIRECT"
		if isDirect {
			directConns++
		} else {
			proxyConns++
		}
	}
	return proxyConns, directConns, totalDown
}
