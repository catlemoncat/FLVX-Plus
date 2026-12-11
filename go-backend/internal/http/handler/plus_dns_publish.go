package handler

import (
	"go-backend/internal/plus/dnspublish"
	"net/http"
	"os"
)

func plusDNSConfig() dnspublish.Config {
	return dnspublish.Config{ZoneID: os.Getenv("FLVX_PLUS_DNS_ZONE_ID"), ZoneName: os.Getenv("FLVX_PLUS_DNS_ZONE_NAME"), Token: os.Getenv("FLVX_PLUS_DNS_TOKEN")}
}
func (h *Handler) plusDNSPublish(apply bool) http.HandlerFunc {
	c := plusDNSConfig()
	return (dnspublish.Service{Config: c, Provider: dnspublish.NewCloudflare(c)}).HTTP(apply, isAdminRequest, h.dnsMonitor.ActiveName())
}

func (h *Handler) plusDNSPodPublish(apply bool) http.HandlerFunc {
	s := dnspublish.NewDNSPodService(os.Getenv("FLVX_PLUS_DNSPOD_ZONE"), os.Getenv("FLVX_PLUS_DNSPOD_SECRET_ID"), os.Getenv("FLVX_PLUS_DNSPOD_SECRET_KEY"))
	return s.HTTP(apply, isAdminRequest, h.dnsMonitor.ActiveName())
}
