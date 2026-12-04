// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Command mcp-radar is a stdio MCP server that watches sources for news.
// See SPEC.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/server"

	mcpradar "github.com/reditelai/mcp-radar"
	"github.com/reditelai/mcp-radar/internal/config"
	"github.com/reditelai/mcp-radar/internal/radar"
	"github.com/reditelai/mcp-radar/internal/tools"
)

// release is set by the release build (-ldflags "-X main.release=yes"): only
// a released binary insists on running inside Miládka.
var release string

func main() {
	cfgPath := flag.String("config", "", "cesta k radar.json (povinné; nemusí ještě existovat)")
	secrets := flag.String("secrets", "", "složka s klíči (výchozí: .miladka/secrets/radar vedle složky s konfigurací)")
	check := flag.Bool("check", false, "jen zkontroluje konfiguraci a skončí")
	pass := flag.Bool("pass", false, "vývoj: jeden průchod, výsledek jako JSON na stdout, nic neoznačí")
	showVersion := flag.Bool("version", false, "vypíše verzi")
	flag.Parse()

	if *showVersion {
		fmt.Println(mcpradar.Version())
		return
	}
	if release == "yes" && config.OutsideMiladka() != "" {
		fmt.Fprintln(os.Stderr, config.MiladkaRequired())
		os.Exit(1)
	}
	if *cfgPath == "" {
		fmt.Fprintln(os.Stderr, "Chybí --config: cesta k radar.json (ve vaultu system/radar.json).")
		os.Exit(2)
	}
	abs, err := filepath.Abs(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cfg, err := config.Load(abs)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	statePath := strings.TrimSuffix(abs, filepath.Ext(abs)) + "-stav.json"
	secretsDir := *secrets
	if secretsDir == "" {
		secretsDir = filepath.Join(filepath.Dir(filepath.Dir(abs)), ".miladka", "secrets", "radar")
	}
	r := radar.New(abs, statePath, secretsDir, mcpradar.Version())

	if *check {
		fmt.Fprintf(os.Stderr, "Konfigurace %s je v pořádku: %d zdrojů.\nStav: %s\nKlíče: %s\n", abs, len(cfg.Sources), statePath, secretsDir)
		return
	}
	if *pass {
		res, err := r.NextPass(context.Background(), true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		printJSON(res)
		return
	}

	s := server.NewMCPServer("mcp-radar", mcpradar.Version(),
		server.WithToolCapabilities(false),
		server.WithInstructions(tools.Instructions),
	)
	tools.Register(s, r)
	if err := server.ServeStdio(s, server.WithErrorLogger(log.New(os.Stderr, "mcp: ", log.LstdFlags))); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}
