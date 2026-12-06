{
  description = "bedocu - self-hosted Markdown documentation app (Go + React/Vite + SQLite)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            # Backend
            go
            gopls
            gotools # goimports, etc.
            golangci-lint
            delve
            air # hot reload for `just dev`
            sqlc # typed queries from SQL
            goose # migrations CLI (migrations are also embedded in the binary)
            sqlite # sqlite3 CLI for inspecting data/bedocu.db

            # Frontend (Biome is pinned in frontend/package.json, run via pnpm)
            nodejs_24
            pnpm

            # Tooling
            just
            git
          ];

          shellHook = ''
            # Use the Nix-provided Go, never auto-download another toolchain.
            export GOTOOLCHAIN=local
            # Pure-Go SQLite (modernc.org/sqlite): keep builds static and CGO-free.
            export CGO_ENABLED=0
            # Keep Go caches inside the project so the shell stays self-contained.
            export GOPATH="$PWD/.go"
            export GOBIN="$GOPATH/bin"
            export PATH="$GOBIN:$PATH"

            echo "bedocu dev shell: go $(go version | cut -d' ' -f3), node $(node --version), pnpm $(pnpm --version)"
          '';
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);

      # TODO(packaging): add packages.default (buildGoModule + pnpm deps) once
      # backend/go.sum and frontend/pnpm-lock.yaml exist, so `nix build` yields the binary.
    };
}
