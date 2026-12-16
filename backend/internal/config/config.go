package config

import (
	"fmt"
	"net"
	"os"
	"strings"
)

const defaultAddr = "0.0.0.0:8080"

type Config struct {
	Addr      string
	StaticDir string
}

func Load() (Config, error) {
	addr := strings.TrimSpace(os.Getenv("HUB_ADDR"))
	if addr == "" {
		addr = defaultAddr
	}

	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid HUB_ADDR %q: %w", addr, err)
	}

	return Config{
		Addr:      addr,
		StaticDir: strings.TrimSpace(os.Getenv("HUB_STATIC_DIR")),
	}, nil
}
