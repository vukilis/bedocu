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
            docker-buildx # BuildKit for `just image` (the Dockerfile needs it); uses the host's Docker daemon
            cloc # line counts
            tokei
            scc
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

      # `nix build` → ./result/bin/bedocu: the SPA built with pnpm (its own
      # derivation, offline from fetchPnpmDeps), embedded into a static Go
      # binary. After changing frontend/pnpm-lock.yaml or backend/go.sum, set
      # the matching hash below to "" (lib.fakeHash) and copy the one Nix prints.
      packages = forAllSystems (
        pkgs:
        let
          inherit (pkgs) lib;
          version = self.shortRev or self.dirtyShortRev or "dev";
          frontendSrc = lib.fileset.toSource {
            root = ./frontend;
            fileset = lib.fileset.difference ./frontend (lib.fileset.maybeMissing ./frontend/node_modules);
          };

          frontend = pkgs.stdenvNoCC.mkDerivation (finalAttrs: {
            pname = "bedocu-frontend";
            inherit version;
            src = frontendSrc;
            pnpmDeps = pkgs.fetchPnpmDeps {
              inherit (finalAttrs) pname version src;
              fetcherVersion = 5;
              hash = "sha256-KvbLAe1dSFrq6A69c3lVzfaJJRS6Yx2ao8+lIwxXVDo=";
            };
            nativeBuildInputs = [
              pkgs.nodejs_24
              pkgs.pnpm
              pkgs.pnpmConfigHook
            ];
            # vite.config.ts writes into ../backend (for go:embed); here the
            # output goes to dist/ and is copied into the Go source below.
            # The build also precompresses assets and checks the JS budget.
            buildPhase = ''
              runHook preBuild
              pnpm exec vite build --outDir dist --emptyOutDir
              runHook postBuild
            '';
            installPhase = ''
              runHook preInstall
              cp -r dist $out
              runHook postInstall
            '';
          });

          bedocu = pkgs.buildGoModule {
            pname = "bedocu";
            inherit version;
            src = lib.fileset.toSource {
              root = ./backend;
              fileset = lib.fileset.difference ./backend (lib.fileset.maybeMissing ./backend/internal/web/dist);
            };
            vendorHash = "sha256-PawNrxzRJOcPVsSw7wGjsjXpVzt+CWxNNJpVw2VxXGo=";
            subPackages = [ "cmd/bedocu" ];
            env.CGO_ENABLED = 0;
            ldflags = [
              "-s"
              "-w"
              "-X main.version=${version}"
              "-X main.buildDate=1970-01-01T00:00:00Z" # reproducible
            ];
            preBuild = ''
              mkdir -p internal/web/dist
              cp -r ${frontend}/. internal/web/dist/
              touch internal/web/dist/.gitkeep
            '';
            # Tests need a writable notes/ tree and take a while; run `just test`.
            doCheck = false;
            passthru = { inherit frontend; };
            meta = {
              description = "Self-hosted Markdown documentation app";
              mainProgram = "bedocu";
            };
          };
        in
        {
          inherit bedocu frontend;
          default = bedocu;
        }
      );
    };
}
