// Package config provides configuration loading and validation for gokit applications.
//
// It uses Viper to load configuration from files and environment variables,
// supporting multiple formats (YAML, JSON, TOML) and environment-specific overrides.
//
// # Usage
//
//	var cfg ServiceConfig
//	err := config.LoadConfig("my-service", &cfg)
//
// Environment variables named with the service prefix override file values: for "my-service",
// MY_SERVICE_DATABASE_HOST binds to the nested key database.host. Other variables are ignored, and
// [WithEnvPrefix] replaces the prefix. Use [LoadStrict] to reject
// unknown keys instead of ignoring them.
//
// # Watching and sinks
//
// [ConfigWatch] streams [ConfigChange] events as configuration entries are set or removed,
// and a [ConfigSink] ([NewInMemoryConfigSink] or [NewFileConfigSink]) persists runtime
// configuration entries. [AppConfig] is the typed contract an application config satisfies
// by embedding *ServiceConfig and implementing ApplyDefaults and Validate.
package config
