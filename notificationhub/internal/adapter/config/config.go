package config

import (
	"time"

	"github.com/pkg/errors"
	"github.com/spf13/viper"
)

var (
	ErrConfig = errors.New("config error")
)

type Config struct {
	viper *viper.Viper
}

func NewConfig(path string) (*Config, error) {
	if path == "" {
		return nil, errors.Wrap(ErrConfig, "invalid path")
	}

	config := &Config{
		viper: viper.New(),
	}

	config.viper.SetConfigFile(path)
	config.viper.SetConfigType("yaml")

	if err := config.viper.ReadInConfig(); err != nil {
		return nil, errors.Wrapf(ErrConfig, "read config failure: %v", err)
	}

	return config, nil
}

func (cfg *Config) GetMailSender() string {
	return cfg.viper.GetString("notificationhub.notifiers.email.sender")
}

func (cfg *Config) GetMailSenderSMTP() string {
	return cfg.viper.GetString("notificationhub.notifiers.email.smtp")
}

func (cfg *Config) GetMailSenderPort() string {
	return cfg.viper.GetString("notificationhub.notifiers.email.port")
}

func (cfg *Config) GetHealthPort() string {
	return cfg.viper.GetString("notificationhub.health.port")
}

func (cfg *Config) GetHealthTimeout() time.Duration {
	timeoutStr := cfg.viper.GetString("notificationhub.health.timeout")
	if timeoutStr == "" {
		return 5 * time.Second
	}

	timeout, err := time.ParseDuration(timeoutStr)
	if err != nil {
		return 5 * time.Second
	}

	return timeout
}

func (cfg *Config) GetLogLevel() string {
	return cfg.viper.GetString("notificationhub.logging.level")
}

func (cfg *Config) GetLogFormat() string {
	return cfg.viper.GetString("notificationhub.logging.format")
}

func (cfg *Config) GetLogAddSource() bool {
	return cfg.viper.GetBool("notificationhub.logging.add_source")
}

func (cfg *Config) GetServiceName() string {
	return cfg.viper.GetString("notificationhub.logging.service_name")
}

func (cfg *Config) GetServiceVersion() string {
	return cfg.viper.GetString("notificationhub.logging.service_version")
}

func (cfg *Config) GetNatsURL() string {
	return cfg.viper.GetString("nats.url")
}

func (cfg *Config) GetNatsSubject() string {
	return cfg.viper.GetString("nats.subject")
}

func (cfg *Config) IsTracingEnabled() bool {
	return cfg.viper.GetBool("tracing.switch_on")
}

func (cfg *Config) GetOtelEndpoint() string {
	return cfg.viper.GetString("tracing.jaeger")
}

func (cfg *Config) ServiceName() string {
	return cfg.GetServiceName()
}

func (cfg *Config) ServiceVersion() string {
	return cfg.GetServiceVersion()
}

func (cfg *Config) LogLevel() string {
	return cfg.GetLogLevel()
}

func (cfg *Config) LogAddSource() bool {
	return cfg.GetLogAddSource()
}

func (cfg *Config) LogFormat() string {
	return cfg.GetLogFormat()
}

func (cfg *Config) TracingEnabled() bool {
	return cfg.IsTracingEnabled()
}

func (cfg *Config) TracingEndpoint() string {
	return cfg.GetOtelEndpoint()
}

func (cfg *Config) ShutdownTimeout() time.Duration {
	timeout := cfg.viper.GetDuration("notificationhub.shutdown_timeout")
	if timeout == 0 {
		return 5 * time.Second
	}

	return timeout
}
