package repo

import "testing"

func TestConfigPolicy(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want ConfigAccessPolicy
	}{
		{name: "app_name is public", key: "app_name", want: ConfigAccessPublic},
		{name: "app_logo is public", key: "app_logo", want: ConfigAccessPublic},
		{name: "app_favicon is public", key: "app_favicon", want: ConfigAccessPublic},
		{name: "app_bg_image is public", key: "app_bg_image", want: ConfigAccessPublic},
		{name: "app_bg_image_light is public", key: "app_bg_image_light", want: ConfigAccessPublic},
		{name: "app_bg_image_dark is public", key: "app_bg_image_dark", want: ConfigAccessPublic},
		{name: "cloudflare_site_key is public", key: "cloudflare_site_key", want: ConfigAccessPublic},
		{name: "is_commercial is public", key: "is_commercial", want: ConfigAccessPublic},
		{name: "hide_footer_brand is public", key: "hide_footer_brand", want: ConfigAccessPublic},
		{name: "jwt_secret is sensitive", key: "jwt_secret", want: ConfigAccessSensitive},
		{name: "license_key is sensitive", key: "license_key", want: ConfigAccessSensitive},
		{name: "cloudflare_secret_key is sensitive", key: "cloudflare_secret_key", want: ConfigAccessSensitive},
		{name: "trimmed public key is public", key: "  APP_NAME  ", want: ConfigAccessPublic},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PolicyForConfig(tt.key); got != tt.want {
				t.Fatalf("PolicyForConfig(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestConfigPolicyHelpers(t *testing.T) {
	publicKeys := []string{"app_name", "app_logo", "app_favicon", "app_bg_image", "app_bg_image_light", "app_bg_image_dark", "cloudflare_site_key", "is_commercial", "hide_footer_brand"}
	for _, key := range publicKeys {
		if !IsPublicConfigKey(key) {
			t.Fatalf("expected %q to be public", key)
		}
	}

	sensitiveKeys := []string{"jwt_secret", "license_key", "license_expiry", "license_machine_id", "machine_fingerprint", "cloudflare_secret_key"}
	for _, key := range sensitiveKeys {
		if !IsSensitiveConfigKey(key) {
			t.Fatalf("expected %q to be sensitive", key)
		}
	}

	input := map[string]string{
		"app_name":              "FLVX",
		"license_key":           "secret-license",
		"cloudflare_secret_key": "secret-cloudflare",
		"jwt_secret":            "secret-jwt",
		"cloudflare_site_key":   "site-key",
	}
	filtered := FilterSensitiveConfigs(input)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 public configs, got %d", len(filtered))
	}
	if filtered["app_name"] != "FLVX" || filtered["cloudflare_site_key"] != "site-key" {
		t.Fatalf("unexpected filtered configs: %+v", filtered)
	}
	if _, ok := filtered["jwt_secret"]; ok {
		t.Fatal("expected jwt_secret to be filtered out")
	}
	if _, ok := filtered["license_key"]; ok {
		t.Fatal("expected license_key to be filtered out")
	}
	if _, ok := filtered["cloudflare_secret_key"]; ok {
		t.Fatal("expected cloudflare_secret_key to be filtered out")
	}
}

func TestFilterBackupConfigsOmitsLicenseState(t *testing.T) {
	filtered := FilterBackupConfigs(map[string]string{
		"app_name":            "Brand",
		"license_key":         "secret-license",
		"license_expiry":      "never",
		"license_machine_id":  "machine-id",
		"is_commercial":       "true",
		"machine_fingerprint": "fingerprint",
	})
	if len(filtered) != 1 || filtered["app_name"] != "Brand" {
		t.Fatalf("unexpected backup configs: %+v", filtered)
	}
}

func TestSystemManagedConfigKeys(t *testing.T) {
	for _, key := range []string{"license_key", "license_expiry", "license_machine_id", "is_commercial", "machine_fingerprint"} {
		if !IsSystemManagedConfigKey(key) {
			t.Fatalf("expected %s to be system managed", key)
		}
	}
	for _, key := range []string{"jwt_secret", "cloudflare_secret_key", "app_name"} {
		if IsSystemManagedConfigKey(key) {
			t.Fatalf("did not expect %s to be system managed", key)
		}
	}
}

func TestPlusAssetConfigPrivateAndSystemManaged(t *testing.T) {
	key := "PLUS_ASSET_NODE_1"
	if IsPublicConfigKey(key) || !IsSensitiveConfigKey(key) || !IsSystemManagedConfigKey(key) {
		t.Fatal("asset config policy not private")
	}
	if len(FilterSensitiveConfigs(map[string]string{key: "value"})) != 0 {
		t.Fatal("asset config leaked")
	}
	// Operational data survives a backup round trip.
	if got := FilterBackupConfigs(map[string]string{key: "value"}); got[key] != "value" {
		t.Fatalf("asset plan must be included in backups, got %+v", got)
	}
}

func TestPlusLinePoolPrivate(t *testing.T) {
	key := " PLUS_LINE_NODE_1 "
	if IsPublicConfigKey(key) || !IsSensitiveConfigKey(key) || !IsSystemManagedConfigKey(key) || !IsPlusPrivateConfigKey(key) {
		t.Fatal("line pool not private")
	}
	if len(FilterSensitiveConfigs(map[string]string{key: "internal-address"})) != 0 {
		t.Fatal("line pool leaked")
	}
	if got := FilterBackupConfigs(map[string]string{key: "internal-address"}); got[key] != "internal-address" {
		t.Fatalf("line pool must be included in backups, got %+v", got)
	}
}

func TestBackupKeepsPlusOperationalDataButNeverSecrets(t *testing.T) {
	in := map[string]string{
		"app_name":                      "Brand",
		"plus_shared_workspace_v1":      `{"name":"ops"}`,
		"plus_alert_thresholds_v1":      `{"cpu":80}`,
		"plus_node_thresholds_v1":       `{}`,
		"plus_asset_node_1":             `{}`,
		"plus_line_node_1":              `{}`,
		"plus_topology_layout:admin":    `{}`,
		"plus_notification_settings_v1": "ciphertext",
		"plus_login_history_v1":         "audit",
		"plus_ops_incidents_v1":         "state",
		"jwt_secret":                    "jwt",
		"cloudflare_secret_key":         "cf",
		"license_key":                   "lic",
		"license_expiry":                "never",
		"license_machine_id":            "m",
		"is_commercial":                 "true",
		"machine_fingerprint":           "fp",
	}
	got := FilterBackupConfigs(in)
	for _, key := range []string{"app_name", "plus_shared_workspace_v1", "plus_alert_thresholds_v1", "plus_node_thresholds_v1", "plus_asset_node_1", "plus_line_node_1", "plus_topology_layout:admin"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("expected %q in backup, got %+v", key, got)
		}
	}
	for _, key := range []string{"plus_notification_settings_v1", "plus_login_history_v1", "plus_ops_incidents_v1", "jwt_secret", "cloudflare_secret_key", "license_key", "license_expiry", "license_machine_id", "is_commercial", "machine_fingerprint"} {
		if _, ok := got[key]; ok {
			t.Fatalf("%q must never be exported", key)
		}
		if !IsBackupExcludedConfigKey(key) {
			t.Fatalf("%q must be backup-excluded", key)
		}
	}
	if len(got) != 7 {
		t.Fatalf("unexpected backup size %d: %+v", len(got), got)
	}
}

func TestPlusIncidentStatePrivate(t *testing.T) {
	key := " PLUS_OPS_INCIDENTS_V1 "
	if !IsPlusPrivateConfigKey(key) || !IsSensitiveConfigKey(key) || !IsSystemManagedConfigKey(key) || IsPublicConfigKey(key) || !IsPlusSecretConfigKey(key) {
		t.Fatal("incident history exposed")
	}
	if len(FilterBackupConfigs(map[string]string{key: "history"})) != 0 || len(FilterSensitiveConfigs(map[string]string{key: "history"})) != 0 {
		t.Fatal("incident history leaked")
	}
}

func TestPlusLoginHistoryPrivate(t *testing.T) {
	key := " PLUS_LOGIN_HISTORY_V1 "
	if !IsPlusPrivateConfigKey(key) || !IsSensitiveConfigKey(key) || !IsSystemManagedConfigKey(key) || IsPublicConfigKey(key) || !IsPlusSecretConfigKey(key) {
		t.Fatal("login history exposed")
	}
	if len(FilterBackupConfigs(map[string]string{key: "history"})) != 0 || len(FilterSensitiveConfigs(map[string]string{key: "history"})) != 0 {
		t.Fatal("login history leaked")
	}
}

func TestPlusAlertThresholdsPrivate(t *testing.T) {
	key := " PLUS_ALERT_THRESHOLDS_V1 "
	if !IsPlusPrivateConfigKey(key) || !IsSystemManagedConfigKey(key) || IsPublicConfigKey(key) || len(FilterSensitiveConfigs(map[string]string{key: "rules"})) != 0 {
		t.Fatal("thresholds not protected")
	}
}

func TestPlusTopologyLayoutPrivate(t *testing.T) {
	for _, key := range []string{"plus_topology_layout:admin", " PLUS_TOPOLOGY_LAYOUT:user:42 "} {
		if IsPublicConfigKey(key) || !IsSensitiveConfigKey(key) || !IsSystemManagedConfigKey(key) || !IsPlusPrivateConfigKey(key) || !IsPlusTopologyLayoutConfigKey(key) {
			t.Fatalf("topology layout key %q not private", key)
		}
		if len(FilterSensitiveConfigs(map[string]string{key: "{}"})) != 0 {
			t.Fatalf("topology layout key %q leaked through sensitive filter", key)
		}
	}
	if IsPlusTopologyLayoutConfigKey("plus_topology_layouts") || IsPlusPrivateConfigKey("topology_layout:admin") {
		t.Fatal("unrelated keys must not be treated as topology layout keys")
	}
}
