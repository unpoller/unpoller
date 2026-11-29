package poller_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/unpoller/unpoller/pkg/poller"
	"golift.io/cnfg"
)

type testTarget struct {
	URL      string `json:"url"       toml:"url"       xml:"url"       yaml:"url"`
	User     string `json:"user"      toml:"user"      xml:"user"      yaml:"user"`
	Pass     string `json:"pass"      toml:"pass"      xml:"pass"      yaml:"pass"`
	APIKey   string `json:"api_key"   toml:"api_key"   xml:"api_key"   yaml:"api_key"`
	CertFile string `json:"cert_file" toml:"cert_file" xml:"cert_file" yaml:"cert_file"`
}

type testServiceConfig struct {
	sync.RWMutex
	Pass          string                 `json:"pass"            toml:"pass"            xml:"pass"            yaml:"pass"`
	Alpha         string                 `json:"alpha"           toml:"alpha"           xml:"alpha"           yaml:"alpha"`
	Zeta          string                 `json:"zeta"            toml:"zeta"            xml:"zeta"            yaml:"zeta"`
	WebConfigFile string                 `json:"web_config_file" toml:"web_config_file" xml:"web_config_file" yaml:"web_config_file"`
	CertFile      string                 `json:"cert_file"       toml:"cert_file"       xml:"cert_file"       yaml:"cert_file"`
	KeyFile       string                 `json:"key_file"        toml:"key_file"        xml:"key_file"        yaml:"key_file"`
	CAFile        string                 `json:"ca_file"         toml:"ca_file"         xml:"ca_file"         yaml:"ca_file"`
	LogFile       string                 `json:"log_file"        toml:"log_file"        xml:"log_file"        yaml:"log_file"`
	Enable        bool                   `json:"enable"          toml:"enable"          xml:"enable,attr"     yaml:"enable"`
	VerifySSL     *bool                  `json:"verify_ssl"      toml:"verify_ssl"      xml:"verify_ssl"      yaml:"verify_ssl"`
	BatchSize     int                    `json:"batch_size"      toml:"batch_size"      xml:"batch_size"      yaml:"batch_size"`
	Interval      cnfg.Duration          `json:"interval"        toml:"interval"        xml:"interval"        yaml:"interval"`
	Plugins       []string               `json:"plugins"         toml:"plugins"         xml:"plugin"          yaml:"plugins"`
	Default       testTarget             `json:"defaults"        toml:"defaults"        xml:"default"         yaml:"defaults"`
	Targets       []*testTarget          `json:"targets"         toml:"target"          xml:"target"          yaml:"targets"`
	Tags          map[string]string      `json:"tags"            toml:"tags"            xml:"tags"            yaml:"tags"`
	Named         map[string]*testTarget `json:"named"           toml:"named"           xml:"named"           yaml:"named"`
}

type testServiceWrapper struct {
	Service *testServiceConfig `json:"service" toml:"service" xml:"service" yaml:"service"`
}

type testDualFieldConfig struct {
	Pass     string `json:"pass"      toml:"pass"      xml:"pass"      yaml:"pass"`
	PassFile string `json:"pass_file" toml:"pass_file" xml:"pass_file" yaml:"pass_file"`
}

type testDualWrapper struct {
	Dual *testDualFieldConfig `json:"dual" toml:"dual" xml:"dual" yaml:"dual"`
}

type testFlatConfig struct {
	Name string `json:"name" toml:"name" xml:"name" yaml:"name"`
}

func writeSecretFile(t *testing.T, dir, name, content string) string {
	t.Helper()

	fullPath := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(fullPath, []byte(content), 0o600))

	return fullPath
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileBasic(t *testing.T) {
	dir := t.TempDir()

	t.Setenv("UP_SERVICE_PASS_FILE", writeSecretFile(t, dir, "pass", "top-secret\n"))
	t.Setenv("UP_SERVICE_DEFAULT_API_KEY_FILE", writeSecretFile(t, dir, "apikey", "key-12345\r\n"))
	t.Setenv("UP_SERVICE_TARGET_0_URL", "https://controller0.local")
	t.Setenv("UP_SERVICE_TARGET_0_PASS_FILE", writeSecretFile(t, dir, "t0pass", "ctrl0-pass\n"))
	t.Setenv("UP_SERVICE_TARGET_1_URL", "https://controller1.local")
	t.Setenv("UP_SERVICE_TARGET_1_API_KEY_FILE", writeSecretFile(t, dir, "t1key", "ctrl1-key"))
	t.Setenv("UP_SERVICE_PLUGIN_0_FILE", writeSecretFile(t, dir, "plug0", "custom.so\n"))
	t.Setenv("UP_SERVICE_ENABLE_FILE", writeSecretFile(t, dir, "enable", "true\n"))
	t.Setenv("UP_SERVICE_VERIFY_SSL_FILE", writeSecretFile(t, dir, "verify", "true\n"))
	t.Setenv("UP_SERVICE_BATCH_SIZE_FILE", writeSecretFile(t, dir, "batch", "42\n"))
	t.Setenv("UP_SERVICE_INTERVAL_FILE", writeSecretFile(t, dir, "interval", "45s\n"))

	cfg := &testServiceWrapper{Service: &testServiceConfig{}}

	changed, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, "top-secret", cfg.Service.Pass)
	assert.Equal(t, "key-12345", cfg.Service.Default.APIKey)
	require.Len(t, cfg.Service.Targets, 2)
	assert.Equal(t, "https://controller0.local", cfg.Service.Targets[0].URL)
	assert.Equal(t, "ctrl0-pass", cfg.Service.Targets[0].Pass)
	assert.Equal(t, "https://controller1.local", cfg.Service.Targets[1].URL)
	assert.Equal(t, "ctrl1-key", cfg.Service.Targets[1].APIKey)
	assert.Equal(t, []string{"custom.so"}, cfg.Service.Plugins)
	assert.True(t, cfg.Service.Enable)
	require.NotNil(t, cfg.Service.VerifySSL)
	assert.True(t, *cfg.Service.VerifySSL)
	assert.Equal(t, 42, cfg.Service.BatchSize)
	assert.Equal(t, 45*time.Second, cfg.Service.Interval.Duration)

	// Verify UnmarshalENV does not leak expanded secrets into os.Environ().
	_, leaked := os.LookupEnv("UP_SERVICE_PASS")
	assert.False(t, leaked)
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileNewlineTrimming(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "unix LF trimmed",
			content: "my-secret\n",
			want:    "my-secret",
		},
		{
			name:    "windows CRLF trimmed",
			content: "my-secret\r\n",
			want:    "my-secret",
		},
		{
			name:    "multiple trailing newlines trimmed",
			content: "my-secret\r\n\n\r\n",
			want:    "my-secret",
		},
		{
			name:    "no trailing newline unchanged",
			content: "my-secret",
			want:    "my-secret",
		},
		{
			name:    "leading internal and trailing spaces preserved",
			content: "  correct horse battery staple \n",
			want:    "  correct horse battery staple ",
		},
		{
			name:    "internal newlines preserved",
			content: "line1\nline2\n",
			want:    "line1\nline2",
		},
		{
			name:    "equals signs in base64 secret preserved",
			content: "c2VjcmV0==\n",
			want:    "c2VjcmV0==",
		},
		{
			name:    "empty file produces empty string",
			content: "",
			want:    "",
		},
		{
			name:    "newline only file produces empty string",
			content: "\r\n",
			want:    "",
		},
		{
			name:    "multi-line PEM secret trims trailing CRLF while preserving internal newlines",
			content: "-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----\r\n",
			want:    "-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			secretPath := writeSecretFile(t, dir, "secret", tc.content)

			t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

			cfg := &testServiceWrapper{Service: &testServiceConfig{}}

			_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.Service.Pass)
		})
	}
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFilePrecedence(t *testing.T) {
	t.Run("direct non-empty env var wins over _FILE", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "pass", "from-file\n")

		t.Setenv("UP_SERVICE_PASS", "from-direct-env")
		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "from-direct-env", cfg.Service.Pass)
	})

	t.Run("direct non-empty env var wins without reading missing _FILE", func(t *testing.T) {
		missingPath := filepath.Join(t.TempDir(), "does-not-exist")

		t.Setenv("UP_SERVICE_PASS", "local-override")
		t.Setenv("UP_SERVICE_PASS_FILE", missingPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "local-override", cfg.Service.Pass)
	})

	t.Run("explicitly empty direct env var falls back to _FILE", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "pass", "from-secret-file\n")

		t.Setenv("UP_SERVICE_PASS", "")
		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "from-secret-file", cfg.Service.Pass)
	})

	t.Run("ParseConfigs precedence direct > _FILE > config file", func(t *testing.T) {
		dir := t.TempDir()
		confPath := writeSecretFile(t, dir, "up.conf", "[poller]\n  debug = false\n  quiet = true\n")
		debugFile := writeSecretFile(t, dir, "debug", "true\n")
		quietFile := writeSecretFile(t, dir, "quiet", "true\n")

		// _FILE overrides config file (debug: false -> true), while direct env overrides _FILE (quiet: true -> false).
		t.Setenv("UP_POLLER_DEBUG_FILE", debugFile)
		t.Setenv("UP_POLLER_QUIET_FILE", quietFile)
		t.Setenv("UP_POLLER_QUIET", "false")

		u := poller.New()
		u.Flags.ConfigFile = confPath

		require.NoError(t, u.ParseConfigs())
		assert.True(t, u.Debug)
		assert.False(t, u.Quiet)
	})
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileEmptyValueIgnored(t *testing.T) {
	t.Run("empty _FILE preserves existing value", func(t *testing.T) {
		t.Setenv("UP_SERVICE_PASS_FILE", "")

		cfg := &testServiceWrapper{Service: &testServiceConfig{Pass: "from-config"}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "from-config", cfg.Service.Pass)
	})

	t.Run("whitespace-only _FILE preserves existing value", func(t *testing.T) {
		t.Setenv("UP_SERVICE_PASS_FILE", "   \t  ")

		cfg := &testServiceWrapper{Service: &testServiceConfig{Pass: "from-config"}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "from-config", cfg.Service.Pass)
	})
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileErrors(t *testing.T) {
	t.Run("missing file returns descriptive error wrapping ErrNotExist", func(t *testing.T) {
		missingPath := filepath.Join(t.TempDir(), "missing-secret")

		t.Setenv("UP_SERVICE_PASS_FILE", missingPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
		assert.Contains(t, err.Error(), missingPath)
	})

	t.Run("directory path returns error with env var name and path", func(t *testing.T) {
		dir := t.TempDir()

		t.Setenv("UP_SERVICE_PASS_FILE", dir)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
		assert.Contains(t, err.Error(), dir)
		assert.Contains(t, err.Error(), "not a regular file")
	})

	t.Run("POSIX FIFO is rejected without blocking", func(t *testing.T) {
		fifoPath := filepath.Join(t.TempDir(), "secret.fifo")
		createTestFIFO(t, fifoPath)

		t.Setenv("UP_SERVICE_PASS_FILE", fifoPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		done := make(chan error, 1)

		go func() {
			_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
			done <- err
		}()

		select {
		case err := <-done:
			require.Error(t, err)
			assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
			assert.Contains(t, err.Error(), fifoPath)
			assert.Contains(t, err.Error(), "not a regular file")
		case <-time.After(5 * time.Second):
			t.Fatal("UnmarshalENV blocked on POSIX FIFO")
		}
	})

	t.Run("exact MaxEnvFileSize file succeeds", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("a", poller.MaxEnvFileSize)
		secretPath := writeSecretFile(t, dir, "exact-max", content)

		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Len(t, cfg.Service.Pass, poller.MaxEnvFileSize)
		assert.Equal(t, content, cfg.Service.Pass)
	})

	t.Run("oversized file is rejected without leaking content", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("s", poller.MaxEnvFileSize+1)
		oversizedPath := writeSecretFile(t, dir, "oversized", content)

		t.Setenv("UP_SERVICE_PASS_FILE", oversizedPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
		assert.Contains(t, err.Error(), oversizedPath)
		assert.Contains(t, err.Error(), "exceeds maximum")
		assert.NotContains(t, err.Error(), "ssss")
		assert.Empty(t, cfg.Service.Pass)
	})

	t.Run("NUL byte in file is rejected without leaking content", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "nul-secret", "secret-prefix\x00secret-suffix")

		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
		assert.Contains(t, err.Error(), secretPath)
		assert.Contains(t, err.Error(), "NUL")
		assert.NotContains(t, err.Error(), "secret-prefix")
		assert.NotContains(t, err.Error(), "secret-suffix")
		assert.Empty(t, cfg.Service.Pass)
	})

	t.Run("symlink to directory is rejected", func(t *testing.T) {
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "target-dir")
		require.NoError(t, os.MkdirAll(targetDir, 0o700))

		linkPath := filepath.Join(dir, "dir-link")
		if err := os.Symlink(targetDir, linkPath); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlinks require elevated privileges on Windows: %v", err)
			}

			require.NoError(t, err)
		}

		t.Setenv("UP_SERVICE_PASS_FILE", linkPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "UP_SERVICE_PASS_FILE")
		assert.Contains(t, err.Error(), linkPath)
		assert.Contains(t, err.Error(), "not a regular file")
	})

	t.Run("multiple missing files report error deterministically by sorted key", func(t *testing.T) {
		dir := t.TempDir()
		missingAlpha := filepath.Join(dir, "missing-alpha")
		missingZeta := filepath.Join(dir, "missing-zeta")

		t.Setenv("UP_SERVICE_ZETA_FILE", missingZeta)
		t.Setenv("UP_SERVICE_ALPHA_FILE", missingAlpha)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "UP_SERVICE_ALPHA_FILE")
		assert.Contains(t, err.Error(), missingAlpha)
	})
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileCollisionProtection(t *testing.T) {
	t.Run("legitimate *_file config fields are never read or hijacked", func(t *testing.T) {
		dir := t.TempDir()
		existingWebCfg := writeSecretFile(t, dir, "web.yml", "tls_server_config:\n  cert_file: /etc/cert.pem\n")
		nonexistentCert := filepath.Join(dir, "cert.pem")
		nonexistentKey := filepath.Join(dir, "key.pem")
		nonexistentCA := filepath.Join(dir, "ca.pem")
		nonexistentLog := filepath.Join(dir, "app.log")

		t.Setenv("UP_SERVICE_WEB_CONFIG_FILE", existingWebCfg)
		t.Setenv("UP_SERVICE_CERT_FILE", nonexistentCert)
		t.Setenv("UP_SERVICE_KEY_FILE", nonexistentKey)
		t.Setenv("UP_SERVICE_CA_FILE", nonexistentCA)
		t.Setenv("UP_SERVICE_LOG_FILE", nonexistentLog)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, existingWebCfg, cfg.Service.WebConfigFile)
		assert.Equal(t, nonexistentCert, cfg.Service.CertFile)
		assert.Equal(t, nonexistentKey, cfg.Service.KeyFile)
		assert.Equal(t, nonexistentCA, cfg.Service.CAFile)
		assert.Equal(t, nonexistentLog, cfg.Service.LogFile)
	})

	t.Run("struct with both foo and foo_file preserves direct foo_file match", func(t *testing.T) {
		dir := t.TempDir()
		literalPath := filepath.Join(dir, "literal-passfile.txt")

		t.Setenv("UP_DUAL_PASS_FILE", literalPath)

		cfg := &testDualWrapper{Dual: &testDualFieldConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, literalPath, cfg.Dual.PassFile)
		assert.Empty(t, cfg.Dual.Pass)
	})

	t.Run("explicit _FILE suffix on a *_file field expands into that field", func(t *testing.T) {
		dir := t.TempDir()
		indirect := writeSecretFile(t, dir, "web-cfg-path", "/etc/unpoller/web.yml\n")

		t.Setenv("UP_SERVICE_WEB_CONFIG_FILE_FILE", indirect)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "/etc/unpoller/web.yml", cfg.Service.WebConfigFile)
	})

	t.Run("unrelated or double-suffixed _FILE env vars are ignored", func(t *testing.T) {
		dir := t.TempDir()

		t.Setenv("UP_CONFIG_FILE", filepath.Join(dir, "nonexistent.conf")+",up.conf")
		t.Setenv("UP_UNRELATED_PLUGIN_PASS_FILE", filepath.Join(dir, "nonexistent-secret"))
		t.Setenv("UP_SERVICE_PASS_FILE_FILE", filepath.Join(dir, "nonexistent-double"))

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Empty(t, cfg.Service.Pass)
	})

	t.Run("scalar map keys ending in _FILE are not hijacked", func(t *testing.T) {
		literalValue := filepath.Join(t.TempDir(), "not-a-secret.log")

		t.Setenv("UP_SERVICE_TAGS_LOG_FILE", literalValue)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, literalValue, cfg.Service.Tags["LOG_FILE"])
	})

	t.Run("map of structs expands secret fields while protecting *_file fields", func(t *testing.T) {
		dir := t.TempDir()
		passFile := writeSecretFile(t, dir, "site-pass", "site-secret\n")
		certPath := filepath.Join(dir, "site-cert.pem")

		t.Setenv("UP_SERVICE_NAMED_site-a_PASS_FILE", passFile)
		t.Setenv("UP_SERVICE_NAMED_site-a_CERT_FILE", certPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		require.Contains(t, cfg.Service.Named, "site-a")
		assert.Equal(t, "site-secret", cfg.Service.Named["site-a"].Pass)
		assert.Equal(t, certPath, cfg.Service.Named["site-a"].CertFile)
	})
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFilePreservesFileSchemeWorkaround(t *testing.T) {
	t.Setenv("UP_SERVICE_PASS", "file:///run/secrets/unifi_pass")

	cfg := &testServiceWrapper{Service: &testServiceConfig{}}

	_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
	require.NoError(t, err)
	assert.Equal(t, "file:///run/secrets/unifi_pass", cfg.Service.Pass)
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileCrossPlatformAndEdgeCases(t *testing.T) {
	t.Run("paths with spaces work cleanly", func(t *testing.T) {
		spacedDir := filepath.Join(t.TempDir(), "nested dir with spaces")
		require.NoError(t, os.MkdirAll(spacedDir, 0o700))

		secretPath := writeSecretFile(t, spacedDir, "my secret.txt", "spaced-secret\r\n")

		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "spaced-secret", cfg.Service.Pass)
	})

	t.Run("empty prefix expands _FILE directly", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "name", "node-secret\n")

		t.Setenv("NAME_FILE", secretPath)

		cfg := &testFlatConfig{}

		_, err := poller.UnmarshalENV(cfg, "")
		require.NoError(t, err)
		assert.Equal(t, "node-secret", cfg.Name)
	})

	t.Run("nil pointer config field resolves _FILE safely", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "pass", "nil-ptr-secret\n")

		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		require.NotNil(t, cfg.Service)
		assert.Equal(t, "nil-ptr-secret", cfg.Service.Pass)
	})

	t.Run("nil embedded poller.Poller pointer resolves _FILE safely", func(t *testing.T) {
		dir := t.TempDir()
		debugPath := writeSecretFile(t, dir, "debug", "true\n")

		t.Setenv("UP_POLLER_DEBUG_FILE", debugPath)

		cfg := &poller.Config{}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		require.NotNil(t, cfg.Poller)
		assert.True(t, cfg.Debug)
	})

	t.Run("read-only 0444 secret file is accepted", func(t *testing.T) {
		dir := t.TempDir()
		secretPath := writeSecretFile(t, dir, "readonly", "ro-secret\n")
		require.NoError(t, os.Chmod(secretPath, 0o444))

		t.Cleanup(func() { _ = os.Chmod(secretPath, 0o600) })

		t.Setenv("UP_SERVICE_PASS_FILE", secretPath)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "ro-secret", cfg.Service.Pass)
	})

	t.Run("symlinked secret file (Kubernetes ..data style) is accepted", func(t *testing.T) {
		dir := t.TempDir()
		versionDir := filepath.Join(dir, "..2026_11_29")
		require.NoError(t, os.MkdirAll(versionDir, 0o700))

		realSecret := writeSecretFile(t, versionDir, "pass", "k8s-secret\n")
		require.NoError(t, os.Chmod(realSecret, 0o444))

		t.Cleanup(func() { _ = os.Chmod(realSecret, 0o600) })

		dataLink := filepath.Join(dir, "..data")
		if err := os.Symlink("..2026_11_29", dataLink); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlinks require elevated privileges on Windows: %v", err)
			}

			require.NoError(t, err)
		}

		secretLink := filepath.Join(dir, "pass")
		if err := os.Symlink(filepath.Join("..data", "pass"), secretLink); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlinks require elevated privileges on Windows: %v", err)
			}

			require.NoError(t, err)
		}

		t.Setenv("UP_SERVICE_PASS_FILE", secretLink)

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Equal(t, "k8s-secret", cfg.Service.Pass)
	})
}

type testENVCustom struct {
	Inner string `xml:"inner"`
	Raw   string `xml:"-"`
}

func (c *testENVCustom) UnmarshalENV(_, envval string) error {
	c.Raw = "env:" + envval

	return nil
}

type testBinCustom struct {
	Inner string `xml:"inner"`
	Raw   string `xml:"-"`
}

func (c *testBinCustom) UnmarshalBinary(data []byte) error {
	c.Raw = "bin:" + string(data)

	return nil
}

type testNamedBytes []byte

type testCustomConfig struct {
	EnvCustom testENVCustom     `xml:"env_custom"`
	BinCustom testBinCustom     `xml:"bin_custom"`
	Blob      []byte            `xml:"blob"`
	NamedBlob testNamedBytes    `xml:"named_blob"`
	BlobMap   map[string][]byte `xml:"blob_map"`
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileCustomUnmarshalers(t *testing.T) {
	dir := t.TempDir()
	envSecret := writeSecretFile(t, dir, "env-secret", "custom-env-val\n")
	binSecret := writeSecretFile(t, dir, "bin-secret", "custom-bin-val\n")
	blobSecret := writeSecretFile(t, dir, "blob-secret", "raw-blob-bytes\n")
	namedElemSecret := writeSecretFile(t, dir, "named-elem", "A\n")
	nonexistent := filepath.Join(dir, "does-not-exist")
	literalMapVal := filepath.Join(dir, "literal-map-bytes")

	t.Setenv("UP_ENV_CUSTOM_FILE", envSecret)
	t.Setenv("UP_ENV_CUSTOM_INNER_FILE", nonexistent)
	t.Setenv("UP_BIN_CUSTOM_FILE", binSecret)
	t.Setenv("UP_BIN_CUSTOM_INNER_FILE", nonexistent)
	t.Setenv("UP_BLOB_FILE", blobSecret)
	t.Setenv("UP_BLOB_0_FILE", nonexistent)
	t.Setenv("UP_NAMED_BLOB_0_FILE", namedElemSecret)
	t.Setenv("UP_BLOB_MAP_key_FILE", literalMapVal)

	cfg := &testCustomConfig{}

	_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
	require.NoError(t, err)
	assert.Equal(t, "env:custom-env-val", cfg.EnvCustom.Raw)
	assert.Empty(t, cfg.EnvCustom.Inner)
	assert.Equal(t, "bin:custom-bin-val", cfg.BinCustom.Raw)
	assert.Empty(t, cfg.BinCustom.Inner)
	assert.Equal(t, []byte("raw-blob-bytes"), cfg.Blob)
	assert.Equal(t, testNamedBytes{'A'}, cfg.NamedBlob)
	require.Contains(t, cfg.BlobMap, "key_FILE")
	assert.Equal(t, []byte(literalMapVal), cfg.BlobMap["key_FILE"])
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileCanonicalSliceIndex(t *testing.T) {
	dir := t.TempDir()
	validSecret := writeSecretFile(t, dir, "t0pass", "canonical-pass\n")
	nonexistent := filepath.Join(dir, "nonexistent")

	t.Setenv("UP_SERVICE_TARGET_0_URL", "https://controller0.local")
	t.Setenv("UP_SERVICE_TARGET_0_PASS_FILE", validSecret)
	t.Setenv("UP_SERVICE_TARGET_00_PASS_FILE", nonexistent)
	t.Setenv("UP_SERVICE_PLUGIN_01_FILE", nonexistent)

	cfg := &testServiceWrapper{Service: &testServiceConfig{}}

	_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
	require.NoError(t, err)
	require.Len(t, cfg.Service.Targets, 1)
	assert.Equal(t, "canonical-pass", cfg.Service.Targets[0].Pass)
}

type cyclicEmbed struct {
	*cyclicEmbed
	Pass string `xml:"pass"`
}

type cyclicMapNode struct {
	Pass string                    `xml:"pass"`
	Next map[string]*cyclicMapNode `xml:"next"`
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFileCyclicTypes(t *testing.T) {
	t.Run("unexported anonymous embed cycle terminates safely", func(t *testing.T) {
		dir := t.TempDir()
		passFile := writeSecretFile(t, dir, "pass", "embed-secret\n")

		t.Setenv("UP_PASS_FILE", passFile)
		t.Setenv("UP_UNKNOWN_FILE", filepath.Join(dir, "nonexistent"))

		cfg := &cyclicEmbed{}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		assert.Nil(t, cfg.cyclicEmbed)
		assert.Equal(t, "embed-secret", cfg.Pass)
	})

	t.Run("recursive map of structs populates nested secrets without infinite recursion", func(t *testing.T) {
		dir := t.TempDir()
		rootPass := writeSecretFile(t, dir, "root-pass", "root-secret\n")
		leafPass := writeSecretFile(t, dir, "leaf-pass", "leaf-secret\n")

		t.Setenv("UP_NEXT_root_PASS_FILE", rootPass)
		t.Setenv("UP_NEXT_root_NEXT_leaf_PASS_FILE", leafPass)

		cfg := &cyclicMapNode{}

		_, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix)
		require.NoError(t, err)
		require.Contains(t, cfg.Next, "root")
		assert.Equal(t, "root-secret", cfg.Next["root"].Pass)
		require.Contains(t, cfg.Next["root"].Next, "leaf")
		assert.Equal(t, "leaf-secret", cfg.Next["root"].Next["leaf"].Pass)
	})
}

// Not parallel: t.Setenv is incompatible with t.Parallel.
func TestUnmarshalENVFilePrefixScoping(t *testing.T) {
	t.Run("non-empty prefix ignores unrelated and partial-prefix _FILE vars", func(t *testing.T) {
		for _, prefix := range []string{poller.ENVConfigPrefix, "up_"} {
			t.Run(prefix, func(t *testing.T) {
				dir := t.TempDir()
				passFile := writeSecretFile(t, dir, "pass", "scoped-secret\n")
				nonexistent := filepath.Join(dir, "nonexistent")

				t.Setenv("OTHER_PASS_FILE", nonexistent)
				t.Setenv("UPX_SERVICE_PASS_FILE", nonexistent)
				t.Setenv("UP_FILE", nonexistent)
				t.Setenv("UP_SERVICE_PASS_FILE", passFile)

				cfg := &testServiceWrapper{Service: &testServiceConfig{}}

				_, err := poller.UnmarshalENV(cfg, prefix)
				require.NoError(t, err)
				assert.Equal(t, "scoped-secret", cfg.Service.Pass)
			})
		}
	})

	t.Run("empty prefix expands matching _FILE and ignores unrelated _FILE", func(t *testing.T) {
		dir := t.TempDir()
		nameFile := writeSecretFile(t, dir, "name", "empty-prefix-secret\n")

		t.Setenv("UNRELATED_SECRET_FILE", filepath.Join(dir, "nonexistent"))
		t.Setenv("NAME_FILE", nameFile)

		cfg := &testFlatConfig{}

		_, err := poller.UnmarshalENV(cfg, "")
		require.NoError(t, err)
		assert.Equal(t, "empty-prefix-secret", cfg.Name)
	})
}

// Not parallel: b.Setenv is incompatible with parallel benchmarks.
func BenchmarkUnmarshalENV(b *testing.B) {
	b.Run("NoFileSecrets_ManyUnrelatedEnv", func(b *testing.B) {
		for i := range 200 {
			b.Setenv(fmt.Sprintf("UNRELATED_%03d", i), "value")
		}

		b.Setenv("OTHER_PASS_FILE", "/nonexistent/other")
		b.ReportAllocs()

		cfg := &poller.Config{Poller: &poller.Poller{}}

		for b.Loop() {
			if _, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("WithFileSecret_ManyUnrelatedEnv", func(b *testing.B) {
		for i := range 200 {
			b.Setenv(fmt.Sprintf("UNRELATED_%03d", i), "value")
		}

		b.Setenv("OTHER_PASS_FILE", "/nonexistent/other")

		secretPath := filepath.Join(b.TempDir(), "pass")
		if err := os.WriteFile(secretPath, []byte("bench-secret\n"), 0o600); err != nil {
			b.Fatal(err)
		}

		b.Setenv("UP_SERVICE_PASS_FILE", secretPath)
		b.ReportAllocs()

		cfg := &testServiceWrapper{Service: &testServiceConfig{}}

		for b.Loop() {
			if _, err := poller.UnmarshalENV(cfg, poller.ENVConfigPrefix); err != nil {
				b.Fatal(err)
			}
		}
	})
}
