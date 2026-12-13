// Command adaptgen writes internal/db/adapter_<engine>_gen.go: a type that
// implements gen.Querier (the SQLite sqlc set, the canonical contract) by
// forwarding every query to the engine's sqlc package and converting its
// Params and Row structs with plain Go struct conversions.
//
// A query an engine can't express the same way is written by hand in
// internal/db/adapter_<engine>.go as a method of <engine>Querier; adaptgen
// skips every method declared there. A query that is missing in the engine
// package or whose types don't convert is left out with a warning on stderr
// (the generated `var _ gen.Querier` line then fails to compile until it is
// written by hand).
//
// Usage, from backend/:
//
//	go run ./internal/db/internal/adaptgen -engine postgres [-strict]
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	var cfg config
	flag.StringVar(&cfg.Engine, "engine", "", "engine name: postgres | mariadb (required)")
	flag.StringVar(&cfg.GenDir, "gen-dir", "./internal/db/gen", "directory of the canonical sqlc package (gen.Querier)")
	flag.StringVar(&cfg.EngineDir, "engine-dir", "", "directory of the engine's sqlc package (default <gen-dir>/<engine>)")
	flag.StringVar(&cfg.Hand, "hand", "", "hand-written adapter file (default ./internal/db/adapter_<engine>.go)")
	flag.StringVar(&cfg.Out, "out", "", `output file, "-" for stdout (default ./internal/db/adapter_<engine>_gen.go)`)
	flag.StringVar(&cfg.Pkg, "pkg", "db", "package name of the output file")
	strict := flag.Bool("strict", false, "exit non-zero when a method is skipped with a warning")
	flag.Parse()

	if cfg.Engine == "" {
		fmt.Fprintln(os.Stderr, "adaptgen: -engine is required")
		flag.Usage()
		os.Exit(2)
	}
	if cfg.EngineDir == "" {
		cfg.EngineDir = filepath.Join(cfg.GenDir, cfg.Engine)
	}
	if cfg.Hand == "" {
		cfg.Hand = filepath.Join("internal", "db", "adapter_"+cfg.Engine+".go")
	}
	if cfg.Out == "" {
		cfg.Out = filepath.Join("internal", "db", "adapter_"+cfg.Engine+"_gen.go")
	}

	res, err := generate(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "adaptgen:", err)
		os.Exit(1)
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "adaptgen: warning:", w)
	}
	if cfg.Out == "-" {
		_, err = os.Stdout.Write(res.Source)
	} else {
		err = os.WriteFile(cfg.Out, res.Source, 0o644) //nolint:gosec // generated source, world-readable like any other
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "adaptgen:", err)
		os.Exit(1)
	}
	if *strict && len(res.Warnings) > 0 {
		os.Exit(1)
	}
}
