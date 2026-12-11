package socket

import (
	"net/http"
	"time"
)

// Limits for the self-upgrade download. UpgradeAgent runs on the serial
// mutation worker while holding the configuration mutation lock, so a transfer
// that never finishes would wedge every later command on the node. The agent
// binary is ~20-40 MB; 512 MiB leaves ample headroom while still refusing a
// runaway or malicious response.
const (
	upgradeMaxBinaryBytes     int64 = 512 << 20
	upgradeDownloadTimeout          = 15 * time.Minute
	upgradeResponseHeaderWait       = 30 * time.Second
)

var upgradeDownloadClient = &http.Client{
	Timeout: upgradeDownloadTimeout,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: upgradeResponseHeaderWait,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
	},
}
