package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Config 配置结构体
type Config struct {
	Addr   string `json:"addr"`
	Secret string `json:"secret"`
	Http   int    `json:"http"`
	Tls    int    `json:"tls"`
	Socks  int    `json:"socks"`
	// Scheme pins the panel transport family ("https" or "http") once the
	// first connection to a scheme-less address has decided it. Written by the
	// agent itself; an explicit scheme in Addr takes precedence.
	Scheme string `json:"scheme,omitempty"`
}

// LoadConfig 加载配置文件
func LoadConfig(configPath string) (*Config, error) {
	// 检查文件是否存在
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("配置文件不存在: %s", configPath)
	}

	// 读取文件内容
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %v", err)
	}

	// 解析JSON
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %v", err)
	}

	// 验证必要的配置项
	if strings.TrimSpace(config.Addr) == "" {
		return nil, fmt.Errorf("服务器地址不能为空")
	}
	// All panel communication is encrypted with the node secret as PSK. An
	// empty secret would make the agent accept and send plaintext commands, so
	// it is a startup error rather than a degraded mode.
	if strings.TrimSpace(config.Secret) == "" {
		return nil, fmt.Errorf("节点密钥 secret 不能为空：节点与面板之间的所有通信都必须加密")
	}
	switch strings.ToLower(strings.TrimSpace(config.Scheme)) {
	case "", "http", "https":
		config.Scheme = strings.ToLower(strings.TrimSpace(config.Scheme))
	default:
		return nil, fmt.Errorf("scheme 取值无效 %q，仅支持 http 或 https", config.Scheme)
	}

	return &config, nil
}
