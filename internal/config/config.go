package config

import (
	"fmt"
	"net/url"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	OutputDir string `yaml:"output_dir"`
	DBPath    string `yaml:"db_path"`
	Feeds     []Feed `yaml:"feeds"`
}

type Feed struct {
	Name     string `yaml:"name"`
	URL      string `yaml:"url"`
	Category string `yaml:"category"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	if cfg.OutputDir == "" {
		cfg.OutputDir = "./output"
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "./rss.db"
	}

	return &cfg, nil
}

func (c *Config) validate() error {
	if len(c.Feeds) == 0 {
		return fmt.Errorf("no feeds configured")
	}

	for i, f := range c.Feeds {
		if f.URL == "" {
			return fmt.Errorf("feed #%d: url is required", i+1)
		}
		if _, err := url.ParseRequestURI(f.URL); err != nil {
			return fmt.Errorf("feed #%d (%s): invalid url: %w", i+1, f.Name, err)
		}
		if f.Name == "" {
			return fmt.Errorf("feed #%d: name is required", i+1)
		}
	}
	return nil
}
