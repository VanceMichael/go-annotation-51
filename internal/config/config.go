package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds application configuration.
type Config struct {
	Port              string
	SchedulerInterval time.Duration
}

// Default returns the default configuration.
func Default() Config {
	return Config{
		Port:              "52296",
		SchedulerInterval: 30 * time.Second,
	}
}

// FromEnv loads configuration from environment variables with defaults.
func FromEnv() Config {
	c := Default()
	if port := os.Getenv("PORT"); port != "" {
		c.Port = port
	}
	if interval := os.Getenv("SCHEDULER_INTERVAL"); interval != "" {
		if secs, err := strconv.Atoi(interval); err == nil && secs > 0 {
			c.SchedulerInterval = time.Duration(secs) * time.Second
		}
	}
	return c
}
