package scaffold

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
)

// notContainers run on a device or a desktop, not as a server.
var notContainers = map[string]bool{"react-native": true, "expo": true, "tauri": true, "electron": true}

func TestDockerProfiles_CoverEveryWebFramework(t *testing.T) {
	frameworks, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, f := range frameworks {
		ids[f.ID] = true
		if DockerSupported(f.ID) == notContainers[f.ID] {
			t.Errorf("framework %q: Docker supported = %v; give it a profile or list it as not a container", f.ID, DockerSupported(f.ID))
		}
	}
	for id := range dockerProfiles {
		if !ids[id] {
			t.Errorf("profile %q matches no framework of the registry", id)
		}
	}
}

func TestDockerfile(t *testing.T) {
	tests := []struct {
		fw   registry.Framework
		pm   packagemanager.PM
		want []string
		not  []string
	}{
		{
			fw:   registry.Framework{ID: "laravel", Ecosystem: "php"},
			want: []string{"FROM node:24-slim AS assets", "RUN npm install", "FROM php:8.5-apache", "APACHE_DOCUMENT_ROOT=/var/www/html/public", "FallbackResource /index.php", "COPY --from=assets /app/public/build ./public/build", "composer install"},
		},
		{
			fw:   registry.Framework{ID: "phalcon", Ecosystem: "php"},
			want: []string{"install-php-extensions intl opcache pdo_mysql pdo_pgsql zip phalcon"},
			not:  []string{"AS assets"},
		},
		{
			fw:   registry.Framework{ID: "vanilla-php", Ecosystem: "php"},
			want: []string{"APACHE_DOCUMENT_ROOT=/var/www/html\n"},
		},
		{
			fw:   registry.Framework{ID: "react-vite", Ecosystem: "js"},
			pm:   packagemanager.PNPM,
			want: []string{"FROM node:24-slim AS build", "RUN corepack enable", "RUN pnpm install", "RUN pnpm run build", "FROM nginx:alpine", "try_files $uri $uri/ /index.html", "COPY --from=build /app/dist /usr/share/nginx/html"},
		},
		{
			fw:   registry.Framework{ID: "gatsby", Ecosystem: "js"},
			pm:   packagemanager.NPM,
			want: []string{"COPY --from=build /app/public /usr/share/nginx/html"},
			not:  []string{"try_files"},
		},
		{
			fw:   registry.Framework{ID: "nextjs", Ecosystem: "js"},
			pm:   packagemanager.Bun,
			want: []string{"FROM oven/bun:1", "RUN bun install", "RUN bun run build", "EXPOSE 3000", `CMD ["bun", "run", "start"]`},
		},
		{
			fw:   registry.Framework{ID: "nestjs", Ecosystem: "js"},
			pm:   packagemanager.NPM,
			want: []string{"RUN npm run build", `CMD ["node", "dist/main"]`},
		},
		{
			fw:   registry.Framework{ID: "fastify", Ecosystem: "js"},
			pm:   packagemanager.NPM,
			want: []string{"ENV FASTIFY_ADDRESS=0.0.0.0", `CMD ["npm", "run", "start"]`},
			not:  []string{"run build"},
		},
		{
			fw:   registry.Framework{ID: "sveltekit", Ecosystem: "js"},
			pm:   packagemanager.NPM,
			want: []string{"# NOTE: SvelteKit needs @sveltejs/adapter-node", `CMD ["node", "build"]`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fw.ID, func(t *testing.T) {
			got := dockerfile(tt.fw, tt.pm)
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("Dockerfile is missing %q:\n%s", want, got)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(got, not) {
					t.Errorf("Dockerfile must not contain %q:\n%s", not, got)
				}
			}
		})
	}
}

func TestComposeAndIgnore(t *testing.T) {
	if got := composeFile(registry.Framework{ID: "nuxt", Ecosystem: "js"}); !strings.Contains(got, `"3000:3000"`) {
		t.Errorf("node compose = %q", got)
	}
	if got := composeFile(registry.Framework{ID: "symfony", Ecosystem: "php"}); !strings.Contains(got, `"8080:80"`) {
		t.Errorf("php compose = %q", got)
	}
	if got := dockerignore(registry.Framework{ID: "symfony", Ecosystem: "php"}); !strings.Contains(got, "vendor") {
		t.Errorf("php .dockerignore = %q", got)
	}
}

func TestDevcontainer(t *testing.T) {
	tests := []struct {
		fw          registry.Framework
		pm          packagemanager.PM
		wantImage   string
		wantInstall string
		wantFeature string
	}{
		{registry.Framework{ID: "nextjs", Ecosystem: "js"}, packagemanager.PNPM, "mcr.microsoft.com/devcontainers/javascript-node:24", "corepack enable && pnpm install", ""},
		{registry.Framework{ID: "elysia", Ecosystem: "js"}, packagemanager.Bun, "mcr.microsoft.com/devcontainers/javascript-node:24", "npm install -g bun && bun install", ""},
		{registry.Framework{ID: "laravel", Ecosystem: "php"}, packagemanager.None, "mcr.microsoft.com/devcontainers/php:8.5", "composer install && npm install", "ghcr.io/devcontainers/features/node:1"},
		{registry.Framework{ID: "tauri", Ecosystem: "js"}, packagemanager.NPM, "mcr.microsoft.com/devcontainers/javascript-node:24", "npm install", "ghcr.io/devcontainers/features/rust:1"},
	}
	for _, tt := range tests {
		t.Run(tt.fw.ID, func(t *testing.T) {
			var got struct {
				Name     string                    `json:"name"`
				Image    string                    `json:"image"`
				Features map[string]map[string]any `json:"features"`
				Install  string                    `json:"postCreateCommand"`
			}
			if err := json.Unmarshal([]byte(devcontainer("my-app", tt.fw, tt.pm)), &got); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			if got.Name != "my-app" || got.Image != tt.wantImage || got.Install != tt.wantInstall {
				t.Errorf("devcontainer = %+v", got)
			}
			if _, ok := got.Features[tt.wantFeature]; tt.wantFeature != "" && !ok {
				t.Errorf("features = %v, want %s", got.Features, tt.wantFeature)
			}
		})
	}
}
