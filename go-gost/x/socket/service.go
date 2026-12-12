package socket

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/go-gost/core/service"
	"github.com/go-gost/x/config"
	parser "github.com/go-gost/x/config/parsing/service"
	kill "github.com/go-gost/x/internal/util/port"
	"github.com/go-gost/x/registry"
	xservice "github.com/go-gost/x/service"
)

type serviceReplacement struct {
	config    config.ServiceConfig
	oldConfig *config.ServiceConfig
}

type parsedService struct {
	config  config.ServiceConfig
	service service.Service
}

// closeParsedServices releases listeners of services that were parsed (and
// therefore already bound their ports) but never registered.
func closeParsedServices(parsed []parsedService) {
	for _, ps := range parsed {
		if ps.service != nil {
			_ = ps.service.Close()
		}
	}
}

func createServices(req createServicesRequest) error {

	if len(req.Data) == 0 {
		return errors.New("services list cannot be empty")
	}

	// 第一阶段：验证所有服务配置。解析即监听端口，因此任何一步失败都要
	// 关闭本批次中已经解析成功的服务，释放其端口。
	var parsedServices []parsedService

	for _, serviceConfig := range req.Data {
		name := strings.TrimSpace(serviceConfig.Name)
		if name == "" {
			closeParsedServices(parsedServices)
			return errors.New("service name is required")
		}
		serviceConfig.Name = name

		if registry.ServiceRegistry().IsRegistered(name) {
			closeParsedServices(parsedServices)
			return errors.New("service " + name + " already exists")
		}

		svc, err := parser.ParseService(&serviceConfig)
		if err != nil {
			closeParsedServices(parsedServices)
			return errors.New("create service " + name + " failed: " + err.Error())
		}

		parsedServices = append(parsedServices, parsedService{serviceConfig, svc})
	}

	// 第二阶段：注册所有服务
	for i, ps := range parsedServices {
		if err := registry.ServiceRegistry().Register(ps.config.Name, ps.service); err != nil {
			// 回滚：注销（并关闭）已注册的服务，关闭尚未注册的服务
			for _, registered := range parsedServices[:i] {
				if registry.ServiceRegistry().Get(registered.config.Name) != nil {
					registry.ServiceRegistry().Unregister(registered.config.Name)
				}
			}
			closeParsedServices(parsedServices[i:])
			return errors.New("service " + ps.config.Name + " already exists")
		}
	}

	// 第三阶段：启动所有服务
	for _, ps := range parsedServices {
		if svc := registry.ServiceRegistry().Get(ps.config.Name); svc != nil {
			go svc.Serve()
		}
	}

	// 第四阶段：更新配置
	return config.OnUpdate(func(c *config.Config) error {
		for i := range parsedServices {
			cfgCopy := parsedServices[i].config
			c.Services = append(c.Services, &cfgCopy)
		}
		return nil
	})
}

func updateServices(req updateServicesRequest) error {

	if len(req.Data) == 0 {
		return errors.New("services list cannot be empty")
	}

	// 第一阶段：验证所有服务名称有效性
	for i := range req.Data {
		name := strings.TrimSpace(req.Data[i].Name)
		if name == "" {
			return errors.New("service name is required")
		}
		req.Data[i].Name = name
	}

	// 第二阶段：逐个更新服务（Upsert模式：存在则更新，不存在则创建）。
	// 配置变更命令由 WebSocket reporter 串行调度，但这里仍保留完整回滚，
	// 避免新配置解析或监听失败后旧服务永久消失。
	originalConfig := config.Global()
	changedServices := make([]serviceReplacement, 0, len(req.Data))
	for i := range req.Data {
		serviceConfig := &req.Data[i]
		name := serviceConfig.Name
		if registry.ServiceRegistry().Get(name) != nil && serviceConfigUnchanged(name, *serviceConfig) {
			continue
		}

		var oldConfig *config.ServiceConfig
		if originalConfig != nil {
			for _, current := range originalConfig.Services {
				if current != nil && strings.TrimSpace(current.Name) == name {
					oldConfig = current
					break
				}
			}
		}

		// 1. 关闭并移除旧服务（如果存在）。同名监听必须先释放端口，
		// 才能创建新 listener。
		if registry.ServiceRegistry().Get(name) != nil {
			registry.ServiceRegistry().Unregister(name)
		}

		// 2. 解析新服务配置。
		svc, err := parser.ParseService(serviceConfig)
		if err != nil {
			rollbackErr := restoreServiceRuntime(name, oldConfig)
			rollbackErr = errors.Join(rollbackErr, rollbackServiceReplacements(changedServices))
			if rollbackErr != nil {
				return fmt.Errorf("create service %s failed: %v; restore previous service failed: %w", name, err, rollbackErr)
			}
			return errors.New("create service " + name + " failed: " + err.Error())
		}

		// 3. 注册并启动新服务。
		if err := registry.ServiceRegistry().Register(name, svc); err != nil {
			svc.Close()
			rollbackErr := restoreServiceRuntime(name, oldConfig)
			rollbackErr = errors.Join(rollbackErr, rollbackServiceReplacements(changedServices))
			if rollbackErr != nil {
				return fmt.Errorf("service %s already exists; restore previous service failed: %w", name, rollbackErr)
			}
			return errors.New("service " + name + " already exists")
		}
		go svc.Serve()
		changedServices = append(changedServices, serviceReplacement{
			config:    *serviceConfig,
			oldConfig: oldConfig,
		})
	}
	if len(changedServices) == 0 {
		return nil
	}

	// 第三阶段：更新配置
	if err := config.OnUpdate(func(c *config.Config) error {
		for i := range changedServices {
			// 创建副本以确保指针安全
			cfgCopy := changedServices[i].config
			found := false
			for j := range c.Services {
				if c.Services[j].Name == cfgCopy.Name {
					c.Services[j] = &cfgCopy
					found = true
					break
				}
			}
			if !found {
				c.Services = append(c.Services, &cfgCopy)
			}
		}
		return nil
	}); err != nil {
		config.Set(originalConfig)
		if rollbackErr := rollbackServiceReplacements(changedServices); rollbackErr != nil {
			return fmt.Errorf("%w; restore previous services failed: %v", err, rollbackErr)
		}
		return err
	}

	return nil
}

func restoreServiceRuntime(name string, serviceConfig *config.ServiceConfig) error {
	name = strings.TrimSpace(name)
	if name == "" || serviceConfig == nil {
		return nil
	}
	if registry.ServiceRegistry().Get(name) != nil {
		registry.ServiceRegistry().Unregister(name)
	}
	// A service that was paused before the failed update has no runtime to
	// restore; the config entry (with its paused flag) is restored by the caller.
	if isPausedConfig(serviceConfig) {
		return nil
	}

	cfgCopy := *serviceConfig
	cfgCopy.Name = name
	svc, err := parser.ParseService(&cfgCopy)
	if err != nil {
		return err
	}
	if err := registry.ServiceRegistry().Register(name, svc); err != nil {
		svc.Close()
		return err
	}
	go svc.Serve()
	return nil
}

func rollbackServiceReplacements(replacements []serviceReplacement) error {
	var rollbackErr error
	for i := len(replacements) - 1; i >= 0; i-- {
		name := strings.TrimSpace(replacements[i].config.Name)
		if name == "" {
			continue
		}
		if registry.ServiceRegistry().Get(name) != nil {
			registry.ServiceRegistry().Unregister(name)
		}
		if err := restoreServiceRuntime(name, replacements[i].oldConfig); err != nil {
			rollbackErr = errors.Join(rollbackErr, fmt.Errorf("restore service %s: %w", name, err))
		}
	}
	return rollbackErr
}

func serviceConfigUnchanged(name string, next config.ServiceConfig) bool {
	cfg := config.Global()
	if cfg == nil {
		return false
	}
	next.Status = nil
	for _, current := range cfg.Services {
		if current == nil || strings.TrimSpace(current.Name) != name {
			continue
		}
		currentCopy := *current
		currentCopy.Status = nil
		return reflect.DeepEqual(currentCopy, next)
	}
	return false
}

func deleteServices(req deleteServicesRequest) error {

	if len(req.Services) == 0 {
		return errors.New("services list cannot be empty")
	}

	// 第一阶段：验证所有服务是否存在
	var servicesToDelete []struct {
		name    string
		service service.Service
	}
	var namesToRemove []string

	for _, serviceName := range req.Services {
		name := strings.TrimSpace(serviceName)
		if name == "" {
			return errors.New("service name is required")
		}
		namesToRemove = append(namesToRemove, name)

		svc := registry.ServiceRegistry().Get(name)
		if svc != nil {
			servicesToDelete = append(servicesToDelete, struct {
				name    string
				service service.Service
			}{name, svc})
		}
	}

	// 第二阶段：删除所有服务
	for _, std := range servicesToDelete {
		registry.ServiceRegistry().Unregister(std.name)
	}
	// 确保所有请求删除的服务都从注册表中移除（即使之前未找到实例）
	for _, name := range namesToRemove {
		if registry.ServiceRegistry().IsRegistered(name) {
			registry.ServiceRegistry().Unregister(name)
		}
	}

	// 第三阶段：更新配置
	err := config.OnUpdate(func(c *config.Config) error {
		services := c.Services
		c.Services = nil
		for _, s := range services {
			shouldDelete := false
			for _, name := range namesToRemove {
				if s.Name == name {
					shouldDelete = true
					break
				}
			}
			if !shouldDelete {
				c.Services = append(c.Services, s)
			}
		}
		return nil
	})
	xservice.GetGlobalTrafficManager().RemoveServices(namesToRemove...)
	return err
}

// isPausedConfig reports whether the config entry carries the paused marker.
func isPausedConfig(serviceConfig *config.ServiceConfig) bool {
	if serviceConfig == nil || serviceConfig.Metadata == nil {
		return false
	}
	paused, _ := serviceConfig.Metadata["paused"].(bool)
	return paused
}

type pausedServiceState struct {
	name          string
	serviceConfig *config.ServiceConfig
}

// pauseServices stops the named services and marks them paused. A paused
// service has no runtime at all: it is unregistered (which closes its
// listener) and only its config entry remains, exactly as the loader leaves a
// paused service after a restart.
func pauseServices(req pauseServicesRequest) error {

	if len(req.Services) == 0 {
		return errors.New("services list cannot be empty")
	}

	cfg := config.Global()
	serviceConfigs := make(map[string]*config.ServiceConfig)
	if cfg != nil {
		for _, s := range cfg.Services {
			if s != nil {
				serviceConfigs[strings.TrimSpace(s.Name)] = s
			}
		}
	}

	// 第一阶段：验证所有服务是否存在
	var servicesToPause []pausedServiceState
	for _, serviceName := range req.Services {
		name := strings.TrimSpace(serviceName)
		if name == "" {
			return errors.New("service name is required")
		}
		serviceConfig := serviceConfigs[name]
		if serviceConfig == nil {
			return fmt.Errorf("service %s configuration not found", name)
		}
		if isPausedConfig(serviceConfig) {
			// Already paused: nothing to stop, nothing to roll back.
			continue
		}
		if registry.ServiceRegistry().Get(name) == nil {
			return fmt.Errorf("service %s not found", name)
		}
		servicesToPause = append(servicesToPause, pausedServiceState{name: name, serviceConfig: serviceConfig})
	}
	if len(servicesToPause) == 0 {
		return nil
	}

	// 第二阶段：事务性暂停所有服务（注销即关闭监听并释放端口）
	var pausedServices []pausedServiceState
	for _, stp := range servicesToPause {
		registry.ServiceRegistry().Unregister(stp.name)

		// 强制断开端口的所有连接
		if stp.serviceConfig.Addr != "" {
			_ = kill.ForceClosePortConnections(stp.serviceConfig.Addr)
		}

		pausedServices = append(pausedServices, stp)
	}

	// 第三阶段：更新配置，标记暂停状态
	err := config.OnUpdate(func(c *config.Config) error {
		for _, stp := range servicesToPause {
			for i := range c.Services {
				if c.Services[i].Name == stp.name {
					if c.Services[i].Metadata == nil {
						c.Services[i].Metadata = make(map[string]any)
					}
					c.Services[i].Metadata["paused"] = true
					break
				}
			}
		}
		return nil
	})

	if err != nil {
		// 配置更新失败，需要回滚所有暂停的服务
		rollbackPausedServices(pausedServices)
		return fmt.Errorf("Failed to update config, rolling back paused services: %v", err)
	}

	return nil
}

// resumeServices re-creates the runtime of paused services from their config
// entries and clears the paused marker. A paused service is not registered
// (neither after pauseServices nor after a restart), so presence in the
// registry is not required.
func resumeServices(req resumeServicesRequest) error {
	if len(req.Services) == 0 {
		return errors.New("services list cannot be empty")
	}

	cfg := config.Global()

	// 第一阶段：验证所有服务配置是否存在，并筛选需要恢复的服务
	var servicesToResume []pausedServiceState
	var skippedServices []string

	for _, serviceName := range req.Services {
		name := strings.TrimSpace(serviceName)
		if name == "" {
			return errors.New("service name is required")
		}

		// 查找配置中的服务
		var serviceConfig *config.ServiceConfig
		if cfg != nil {
			for _, s := range cfg.Services {
				if s != nil && strings.TrimSpace(s.Name) == name {
					serviceConfig = s
					break
				}
			}
		}
		if serviceConfig == nil {
			return fmt.Errorf("service %s configuration not found", name)
		}

		// 如果服务没有暂停(即正在运行)，跳过
		if !isPausedConfig(serviceConfig) {
			skippedServices = append(skippedServices, name)
			continue
		}

		servicesToResume = append(servicesToResume, pausedServiceState{name: name, serviceConfig: serviceConfig})
	}
	if len(skippedServices) > 0 {
		fmt.Printf("ℹ️ 以下服务未处于暂停状态，跳过恢复: %s\n", strings.Join(skippedServices, ", "))
	}
	if len(servicesToResume) == 0 {
		return nil
	}

	// 第二阶段：事务性恢复所有服务
	var resumedServices []pausedServiceState

	for _, str := range servicesToResume {
		// 清理可能残留的运行时（旧版本 Agent 暂停时未注销）
		if registry.ServiceRegistry().Get(str.name) != nil {
			registry.ServiceRegistry().Unregister(str.name)
			if str.serviceConfig.Addr != "" {
				_ = kill.ForceClosePortConnections(str.serviceConfig.Addr)
			}
			// 等待端口释放
			time.Sleep(500 * time.Millisecond)
		}

		// 重新解析并启动服务（解析时不携带 paused 标记）
		cfgCopy := *str.serviceConfig
		svc, err := parser.ParseService(&cfgCopy)
		if err != nil {
			rollbackResumedServices(resumedServices)
			return fmt.Errorf("resume service %s failed: %s", str.name, err.Error())
		}

		if err := registry.ServiceRegistry().Register(str.name, svc); err != nil {
			svc.Close()
			rollbackResumedServices(resumedServices)
			return fmt.Errorf("service %s already exists", str.name)
		}

		go svc.Serve()

		resumedServices = append(resumedServices, str)
	}

	// 第三阶段：更新配置，移除暂停状态
	err := config.OnUpdate(func(c *config.Config) error {
		for _, str := range servicesToResume {
			for i := range c.Services {
				if c.Services[i].Name == str.name {
					if c.Services[i].Metadata != nil {
						delete(c.Services[i].Metadata, "paused")
						// 如果 metadata 为空，设置为 nil
						if len(c.Services[i].Metadata) == 0 {
							c.Services[i].Metadata = nil
						}
					}
					break
				}
			}
		}
		return nil
	})

	if err != nil {
		// 配置更新失败，回滚所有已恢复的服务
		rollbackResumedServices(resumedServices)
		return fmt.Errorf("Failed to update config, rolling back resumed services: %v", err)
	}

	return nil
}

// rollbackPausedServices re-creates the runtime of services that were just
// unregistered by a pause that could not be completed.
func rollbackPausedServices(pausedServices []pausedServiceState) {
	for _, pss := range pausedServices {
		if registry.ServiceRegistry().Get(pss.name) != nil {
			continue
		}
		cfgCopy := *pss.serviceConfig
		svc, err := parser.ParseService(&cfgCopy)
		if err != nil {
			fmt.Printf("⚠️ 回滚暂停失败，无法重建服务 %s: %v\n", pss.name, err)
			continue
		}

		if err := registry.ServiceRegistry().Register(pss.name, svc); err != nil {
			svc.Close()
			fmt.Printf("⚠️ 回滚暂停失败，无法注册服务 %s: %v\n", pss.name, err)
			continue
		}

		go svc.Serve()

		// 移除暂停状态标记
		config.OnUpdate(func(c *config.Config) error {
			for i := range c.Services {
				if c.Services[i].Name == pss.name {
					if c.Services[i].Metadata != nil {
						delete(c.Services[i].Metadata, "paused")
						if len(c.Services[i].Metadata) == 0 {
							c.Services[i].Metadata = nil
						}
					}
					break
				}
			}
			return nil
		})
	}
}

// rollbackResumedServices returns services that were just resumed to the
// paused state: their runtime is unregistered (closing the listener) and the
// paused marker is restored.
func rollbackResumedServices(resumedServices []pausedServiceState) {
	for _, rss := range resumedServices {
		if registry.ServiceRegistry().Get(rss.name) != nil {
			registry.ServiceRegistry().Unregister(rss.name)
		}

		// 重新标记为暂停状态
		config.OnUpdate(func(c *config.Config) error {
			for i := range c.Services {
				if c.Services[i].Name == rss.name {
					if c.Services[i].Metadata == nil {
						c.Services[i].Metadata = make(map[string]any)
					}
					c.Services[i].Metadata["paused"] = true
					break
				}
			}
			return nil
		})
	}
}

type resumeServicesRequest struct {
	Services []string `json:"services"`
}

type pauseServicesRequest struct {
	Services []string `json:"services"`
}

type deleteServicesRequest struct {
	Services []string `json:"services"`
}

type updateServicesRequest struct {
	Data []config.ServiceConfig `json:"data"`
}

type createServicesRequest struct {
	Data []config.ServiceConfig `json:"data"`
}
