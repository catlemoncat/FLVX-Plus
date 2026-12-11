package repo

import (
	"go-backend/internal/plus/assetplan"
	"go-backend/internal/plus/linepool"
	"go-backend/internal/plus/opscenter"
	"strings"
)

type ConfigAccessPolicy string

const (
	ConfigAccessPublic    ConfigAccessPolicy = "public"
	ConfigAccessSensitive ConfigAccessPolicy = "sensitive"
)

var publicConfigKeys = map[string]struct{}{
	"app_name":            {},
	"app_logo":            {},
	"app_favicon":         {},
	"app_bg_image":        {},
	"app_bg_image_light":  {},
	"app_bg_image_dark":   {},
	"cloudflare_site_key": {},
	"is_commercial":       {},
	"hide_footer_brand":   {},
}

var sensitiveConfigKeys = map[string]struct{}{
	"jwt_secret":            {},
	"license_key":           {},
	"license_expiry":        {},
	"license_machine_id":    {},
	"machine_fingerprint":   {},
	"cloudflare_secret_key": {},
}

var systemManagedConfigKeys = map[string]struct{}{
	"license_key":         {},
	"license_expiry":      {},
	"license_machine_id":  {},
	"is_commercial":       {},
	"machine_fingerprint": {},
}

func PolicyForConfig(name string) ConfigAccessPolicy {
	if IsPublicConfigKey(name) {
		return ConfigAccessPublic
	}
	if IsSensitiveConfigKey(name) {
		return ConfigAccessSensitive
	}
	return ConfigAccessSensitive
}

func IsPublicConfigKey(name string) bool {
	_, ok := publicConfigKeys[normalizeConfigKey(name)]
	return ok
}

func IsPlusAssetConfigKey(name string) bool {
	return strings.HasPrefix(normalizeConfigKey(name), assetplan.KeyPrefix)
}

// PlusTopologyLayoutKeyPrefix stores per-user / shared-admin topology canvas
// layouts. The handler writes them through the repository directly; they must
// never be readable through the generic config endpoints by other users.
const PlusTopologyLayoutKeyPrefix = "plus_topology_layout:"

func IsPlusTopologyLayoutConfigKey(name string) bool {
	return strings.HasPrefix(normalizeConfigKey(name), PlusTopologyLayoutKeyPrefix)
}

// IsPlusSecretConfigKey reports plus keys that hold credentials or audit data
// bound to this instance: encrypted Telegram settings (ciphertext of this
// instance's FLVX_PLUS_NOTIFICATION_KEY), the login audit trail and the live
// incident state machine. They never leave the instance through a backup.
func IsPlusSecretConfigKey(name string) bool {
	switch normalizeConfigKey(name) {
	case "plus_notification_settings_v1", opscenter.LoginHistoryKey, opscenter.IncidentKey:
		return true
	}
	return false
}

// IsPlusPrivateConfigKey reports every key that is written through a dedicated
// plus endpoint and must never be read or written through the generic config
// endpoints (/config/get, /config/list, /config/update).
func IsPlusPrivateConfigKey(name string) bool {
	key := normalizeConfigKey(name)
	if IsPlusSecretConfigKey(key) {
		return true
	}
	switch key {
	case "plus_shared_workspace_v1", opscenter.NodeThresholdsKey, opscenter.ThresholdsKey:
		return true
	}
	return IsPlusAssetConfigKey(name) || strings.HasPrefix(key, linepool.KeyPrefix) || IsPlusTopologyLayoutConfigKey(name)
}

// IsBackupExcludedConfigKey decides what a backup export leaves out: secrets
// (JWT, Cloudflare secret, plus credentials/audit state) and license state
// that is bound to the machine. Plus operational data (alert thresholds, node
// rules, asset plans, line pools, topology layouts, shared workspace brand)
// is included so an export -> restore round trip does not lose it; the
// dedicated plus endpoints re-validate every value when it is read back.
func IsBackupExcludedConfigKey(name string) bool {
	key := normalizeConfigKey(name)
	if IsPlusSecretConfigKey(key) {
		return true
	}
	if _, ok := sensitiveConfigKeys[key]; ok {
		return true
	}
	_, ok := systemManagedConfigKeys[key]
	return ok
}

func IsSensitiveConfigKey(name string) bool {
	if IsPlusPrivateConfigKey(name) {
		return true
	}
	_, ok := sensitiveConfigKeys[normalizeConfigKey(name)]
	return ok
}

func IsSystemManagedConfigKey(name string) bool {
	if IsPlusPrivateConfigKey(name) {
		return true
	}
	_, ok := systemManagedConfigKeys[normalizeConfigKey(name)]
	return ok
}

func FilterSensitiveConfigs(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for name, value := range in {
		if IsSensitiveConfigKey(name) {
			continue
		}
		out[name] = value
	}
	return out
}

func FilterBackupConfigs(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for name, value := range in {
		if IsBackupExcludedConfigKey(name) {
			continue
		}
		out[name] = value
	}
	return out
}

func normalizeConfigKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}
