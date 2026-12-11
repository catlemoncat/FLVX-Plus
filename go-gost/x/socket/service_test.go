package socket

import (
	"net"
	"testing"

	corelogger "github.com/go-gost/core/logger"
	"github.com/go-gost/core/service"
	"github.com/go-gost/x/config"
	_ "github.com/go-gost/x/handler/auto"
	_ "github.com/go-gost/x/listener/tcp"
	xlogger "github.com/go-gost/x/logger"
	"github.com/go-gost/x/registry"
)

type recordingService struct {
	closed int
}

func TestUpdateServicesParseFailureRestoresPreviousRuntime(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	name := "restore_after_failed_update_tdd"
	existing := &recordingService{}
	registry.ServiceRegistry().Unregister(name)
	t.Cleanup(func() { registry.ServiceRegistry().Unregister(name) })
	if err := registry.ServiceRegistry().Register(name, service.Service(existing)); err != nil {
		t.Fatalf("register existing service: %v", err)
	}

	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	serviceConfig := config.ServiceConfig{Name: name, Addr: "127.0.0.1:0"}
	config.Set(&config.Config{Services: []*config.ServiceConfig{&serviceConfig}})

	invalid := serviceConfig
	invalid.Listener = &config.ListenerConfig{Type: "listener-does-not-exist"}
	if err := updateServices(updateServicesRequest{Data: []config.ServiceConfig{invalid}}); err == nil {
		t.Fatalf("expected invalid service update to fail")
	}
	if existing.closed != 1 {
		t.Fatalf("expected old runtime to be closed once, got %d", existing.closed)
	}
	if registry.ServiceRegistry().Get(name) == nil {
		t.Fatalf("expected previous runtime to be restored")
	}

	cfg := config.Global()
	if len(cfg.Services) != 1 || cfg.Services[0] == nil || cfg.Services[0].Name != name {
		t.Fatalf("expected previous config to remain, got %#v", cfg.Services)
	}
	if cfg.Services[0].Listener != nil {
		t.Fatalf("expected previous listener config to remain unchanged")
	}
}

func (s *recordingService) Serve() error   { return nil }
func (s *recordingService) Addr() net.Addr { return nil }
func (s *recordingService) Close() error {
	s.closed++
	return nil
}

// reserveLocalPort returns a free loopback port that is not listened on.
func reserveLocalPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// When a later service in an AddService batch fails, the services parsed
// before it (which already bound their ports) must be closed again.
func TestCreateServicesClosesEarlierParsedServicesOnFailure(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	config.Set(&config.Config{})

	first := "batch_first_tdd"
	dup := "batch_duplicate_tdd"
	registry.ServiceRegistry().Unregister(first)
	registry.ServiceRegistry().Unregister(dup)
	t.Cleanup(func() {
		registry.ServiceRegistry().Unregister(first)
		registry.ServiceRegistry().Unregister(dup)
	})
	if err := registry.ServiceRegistry().Register(dup, service.Service(&recordingService{})); err != nil {
		t.Fatal(err)
	}

	addr := reserveLocalPort(t)
	err := createServices(createServicesRequest{Data: []config.ServiceConfig{
		{Name: first, Addr: addr},
		{Name: dup, Addr: "127.0.0.1:0"},
	}})
	if err == nil {
		t.Fatal("expected batch to fail on the duplicate service")
	}
	if registry.ServiceRegistry().Get(first) != nil {
		t.Fatal("first service must not stay registered after a failed batch")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port of the failed batch's first service must be released: %v", err)
	}
	ln.Close()
	if len(config.Global().Services) != 0 {
		t.Fatalf("config must not contain services of a failed batch: %#v", config.Global().Services)
	}

	// Same when parsing (not registering) a later service fails.
	addr = reserveLocalPort(t)
	err = createServices(createServicesRequest{Data: []config.ServiceConfig{
		{Name: first, Addr: addr},
		{Name: "batch_invalid_tdd", Addr: "127.0.0.1:0", Listener: &config.ListenerConfig{Type: "listener-does-not-exist"}},
	}})
	if err == nil {
		t.Fatal("expected batch to fail on the invalid service")
	}
	ln, err = net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port must be released after a parse failure later in the batch: %v", err)
	}
	ln.Close()
}

func pausedFlag(t *testing.T, name string) bool {
	t.Helper()
	for _, s := range config.Global().Services {
		if s != nil && s.Name == name {
			return isPausedConfig(s)
		}
	}
	t.Fatalf("service %s missing from config", name)
	return false
}

// Pause releases the runtime (and its port) and only keeps the config entry;
// resume rebuilds the runtime from that entry. This mirrors how the loader
// treats a paused service after a restart, so resume also works then.
func TestPauseUnregistersRuntimeAndResumeRecreatesIt(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	config.Set(&config.Config{})

	name := "pause_resume_tdd"
	registry.ServiceRegistry().Unregister(name)
	t.Cleanup(func() { registry.ServiceRegistry().Unregister(name) })

	addr := reserveLocalPort(t)
	if err := createServices(createServicesRequest{Data: []config.ServiceConfig{{Name: name, Addr: addr}}}); err != nil {
		t.Fatal(err)
	}
	if registry.ServiceRegistry().Get(name) == nil {
		t.Fatal("service must be registered after creation")
	}

	if err := pauseServices(pauseServicesRequest{Services: []string{name}}); err != nil {
		t.Fatal(err)
	}
	if registry.ServiceRegistry().Get(name) != nil {
		t.Fatal("paused service must not keep a registered runtime")
	}
	if !pausedFlag(t, name) {
		t.Fatal("paused flag must be set")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("paused service must release its port: %v", err)
	}
	ln.Close()

	// Pausing again is a no-op, not an error.
	if err := pauseServices(pauseServicesRequest{Services: []string{name}}); err != nil {
		t.Fatalf("pausing a paused service must be a no-op: %v", err)
	}

	if err := resumeServices(resumeServicesRequest{Services: []string{name}}); err != nil {
		t.Fatal(err)
	}
	if registry.ServiceRegistry().Get(name) == nil {
		t.Fatal("resumed service must be registered again")
	}
	if pausedFlag(t, name) {
		t.Fatal("paused flag must be cleared after resume")
	}
	if _, err := net.Listen("tcp", addr); err == nil {
		t.Fatal("resumed service must be listening on its port again")
	}

	// A paused service whose runtime cannot be rebuilt stays paused.
	if err := pauseServices(pauseServicesRequest{Services: []string{name}}); err != nil {
		t.Fatal(err)
	}
	blocker, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	if err := resumeServices(resumeServicesRequest{Services: []string{name}}); err == nil {
		t.Fatal("resume must fail while the port is taken")
	}
	if registry.ServiceRegistry().Get(name) != nil || !pausedFlag(t, name) {
		t.Fatal("failed resume must leave the service paused and unregistered")
	}
}

func TestUpdateServicesSkipsUnchangedServiceWithoutRestart(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	name := "unchanged_service_tdd"
	existing := &recordingService{}

	registry.ServiceRegistry().Unregister(name)
	defer registry.ServiceRegistry().Unregister(name)
	if err := registry.ServiceRegistry().Register(name, service.Service(existing)); err != nil {
		t.Fatalf("register existing service: %v", err)
	}

	originalConfig := config.Global()
	defer config.Set(originalConfig)
	serviceConfig := config.ServiceConfig{Name: name, Addr: "127.0.0.1:0"}
	config.Set(&config.Config{Services: []*config.ServiceConfig{&serviceConfig}})

	if err := updateServices(updateServicesRequest{Data: []config.ServiceConfig{serviceConfig}}); err != nil {
		t.Fatalf("unchanged update should succeed without parsing/restarting: %v", err)
	}
	if existing.closed != 0 {
		t.Fatalf("unchanged service was restarted, closed %d times", existing.closed)
	}
	if got := registry.ServiceRegistry().Get(name); got != service.Service(existing) {
		t.Fatalf("expected existing service to remain registered")
	}
}
