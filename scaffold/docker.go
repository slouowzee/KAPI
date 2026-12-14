package scaffold

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
)

type dockerKind int

const (
	DOCKER_STATIC dockerKind = iota // built, then served by nginx
	DOCKER_NODE                     // a JS server
	DOCKER_PHP                      // Apache + PHP, front controller
)

// dockerProfile is what a framework needs to run in a container.
type dockerProfile struct {
	kind dockerKind
	// build runs the project's build script before starting it.
	build bool
	// out is the build output a static site serves.
	out string
	// spa sends unknown paths to index.html for client-side routing.
	spa bool
	// start is the server command; empty runs the start script.
	start []string
	// docroot is the PHP document root, relative to the project.
	docroot string
	// exts are PHP extensions beyond the common set.
	exts []string
	// assets builds the Vite assets of a PHP project in a Node stage.
	assets bool
	// env is set in the image, e.g. to listen on every interface.
	env map[string]string
	// note is written at the top of the Dockerfile when the generated
	// project needs a change before the image works.
	note string
}

// dockerProfiles covers every web framework of the registry; mobile and
// desktop frameworks (React Native, Expo, Tauri, Electron) do not run as a
// container and are left out on purpose.
var dockerProfiles = map[string]dockerProfile{
	"laravel":             {kind: DOCKER_PHP, docroot: "public", assets: true},
	"laravel-starter-kit": {kind: DOCKER_PHP, docroot: "public", assets: true},
	"symfony":             {kind: DOCKER_PHP, docroot: "public"},
	"symfony-skeleton":    {kind: DOCKER_PHP, docroot: "public"},
	"api-platform":        {kind: DOCKER_PHP, docroot: "public"},
	"slim":                {kind: DOCKER_PHP, docroot: "public"},
	"codeigniter":         {kind: DOCKER_PHP, docroot: "public"},
	"yii":                 {kind: DOCKER_PHP, docroot: "web"},
	"wordpress":           {kind: DOCKER_PHP, docroot: "web", exts: []string{"gd", "exif"}},
	"drupal":              {kind: DOCKER_PHP, docroot: "web", exts: []string{"gd"}},
	"cakephp":             {kind: DOCKER_PHP, docroot: "webroot"},
	"laminas":             {kind: DOCKER_PHP, docroot: "public"},
	"phalcon":             {kind: DOCKER_PHP, docroot: "public", exts: []string{"phalcon"}},
	"fuelphp":             {kind: DOCKER_PHP, docroot: "public"},
	"leafphp":             {kind: DOCKER_PHP, docroot: "public"},
	"vanilla-php":         {kind: DOCKER_PHP, docroot: "."},

	"react-vite":      {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"vue-vite":        {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"svelte-vite":     {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"vanilla-vite":    {kind: DOCKER_STATIC, build: true, out: "dist"},
	"react-vite-js":   {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"vue-vite-js":     {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"svelte-vite-js":  {kind: DOCKER_STATIC, build: true, out: "dist", spa: true},
	"vanilla-vite-js": {kind: DOCKER_STATIC, build: true, out: "dist"},
	"astro":           {kind: DOCKER_STATIC, build: true, out: "dist"},
	"gatsby":          {kind: DOCKER_STATIC, build: true, out: "public"},

	"nextjs":       {kind: DOCKER_NODE, build: true},
	"remix":        {kind: DOCKER_NODE, build: true},
	"react-router": {kind: DOCKER_NODE, build: true},
	"nuxt":         {kind: DOCKER_NODE, build: true, start: []string{"node", ".output/server/index.mjs"}},
	"analog":       {kind: DOCKER_NODE, build: true, start: []string{"node", "dist/analog/server/index.mjs"}},
	"nestjs":       {kind: DOCKER_NODE, build: true, start: []string{"node", "dist/main"}},
	"express":      {kind: DOCKER_NODE},
	"fastify":      {kind: DOCKER_NODE, env: map[string]string{"FASTIFY_ADDRESS": "0.0.0.0"}},
	"elysia":       {kind: DOCKER_NODE, start: []string{"bun", "run", "src/index.ts"}},
	"sveltekit": {kind: DOCKER_NODE, build: true, start: []string{"node", "build"},
		note: "SvelteKit needs @sveltejs/adapter-node instead of adapter-auto to build a Node server."},
	"qwik": {kind: DOCKER_NODE, build: true, start: []string{"node", "server/entry.express"},
		note: "Qwik needs a server adapter first: run `npm run qwik add express`."},
	"tanstack-start": {kind: DOCKER_NODE, build: true,
		note: "Check that the start script serves the production build."},
	"hono": {kind: DOCKER_NODE, build: true,
		note: "Hono runs here as a Node server: this needs the nodejs template and its build/start scripts."},
}

// DockerSupported reports whether kapi can write a Dockerfile for the
// framework.
func DockerSupported(fwID string) bool {
	_, ok := dockerProfiles[fwID]
	return ok
}

// nodeImage is Debian-based: Alpine's musl resolver fails on some Docker
// DNS setups (npm install then hangs on EAI_AGAIN).
const nodeImage = "node:24-slim"

func dockerfile(fw registry.Framework, pm packagemanager.PM) string {
	p := dockerProfiles[fw.ID]
	var sb strings.Builder
	if p.note != "" {
		sb.WriteString("# NOTE: " + p.note + "\n\n")
	}
	switch p.kind {
	case DOCKER_PHP:
		writePHPDockerfile(&sb, p, pm)
	case DOCKER_STATIC:
		writeJSInstall(&sb, pm, "build")
		fmt.Fprintf(&sb, "RUN %s run build\n\nFROM nginx:alpine\n", pm.String())
		if p.spa {
			sb.WriteString("# NOTE: unknown paths fall back to index.html for client-side routing.\n" +
				`RUN printf 'server {\n  listen 80;\n  root /usr/share/nginx/html;\n  location / {\n    try_files $uri $uri/ /index.html;\n  }\n}\n' > /etc/nginx/conf.d/default.conf` + "\n")
		}
		fmt.Fprintf(&sb, "COPY --from=build /app/%s /usr/share/nginx/html\nEXPOSE 80\n", p.out)
	case DOCKER_NODE:
		writeJSInstall(&sb, pm, "")
		if p.build {
			fmt.Fprintf(&sb, "RUN %s run build\n", pm.String())
		}
		sb.WriteString("ENV NODE_ENV=production PORT=3000 HOST=0.0.0.0 HOSTNAME=0.0.0.0\n")
		for _, k := range slices.Sorted(maps.Keys(p.env)) {
			fmt.Fprintf(&sb, "ENV %s=%s\n", k, p.env[k])
		}
		start := p.start
		if len(start) == 0 {
			start = []string{pm.String(), "run", "start"}
		}
		fmt.Fprintf(&sb, "EXPOSE 3000\nCMD [%s]\n", quoteArgs(start))
	}
	return sb.String()
}

// writeJSInstall starts a stage with the project and its dependencies.
// ponytail: copies the whole project before installing, so any change
// reinstalls the dependencies; copy the lockfile first if builds get slow.
func writeJSInstall(sb *strings.Builder, pm packagemanager.PM, stage string) {
	image := nodeImage
	if pm == packagemanager.Bun {
		image = "oven/bun:1"
	}
	if stage != "" {
		fmt.Fprintf(sb, "FROM %s AS %s\n", image, stage)
	} else {
		fmt.Fprintf(sb, "FROM %s\n", image)
	}
	sb.WriteString("WORKDIR /app\nCOPY . .\n")
	if pm == packagemanager.PNPM || pm == packagemanager.Yarn {
		sb.WriteString("RUN corepack enable\n")
	}
	// NOTE: not the frozen CI install: several initializers (create-vite,
	// composer create-project) leave no lockfile behind.
	fmt.Fprintf(sb, "RUN %s install\n", pm.String())
}

func writePHPDockerfile(sb *strings.Builder, p dockerProfile, pm packagemanager.PM) {
	if p.assets {
		if pm == packagemanager.None {
			pm = packagemanager.NPM
		}
		writeJSInstall(sb, pm, "assets")
		fmt.Fprintf(sb, "RUN %s run build\n\n", pm.String())
	}
	exts := append([]string{"intl", "opcache", "pdo_mysql", "pdo_pgsql", "zip"}, p.exts...)
	docroot := "/var/www/html"
	if p.docroot != "." {
		docroot += "/" + p.docroot
	}
	fmt.Fprintf(sb, `FROM php:8.5-apache
COPY --from=mlocati/php-extension-installer /usr/bin/install-php-extensions /usr/local/bin/
COPY --from=composer:2 /usr/bin/composer /usr/bin/composer
RUN install-php-extensions %s

# NOTE: every unknown path goes to the front controller, with or without .htaccess.
ENV APACHE_DOCUMENT_ROOT=%s
RUN sed -ri -e 's!/var/www/html!${APACHE_DOCUMENT_ROOT}!g' /etc/apache2/sites-available/*.conf \
 && echo 'FallbackResource /index.php' > /etc/apache2/conf-enabled/fallback.conf \
 && a2enmod rewrite

WORKDIR /var/www/html
COPY . .
`, strings.Join(exts, " "), docroot)
	if p.assets {
		fmt.Fprintf(sb, "COPY --from=assets /app/%s/build ./%s/build\n", p.docroot, p.docroot)
	}
	sb.WriteString("RUN composer install --no-interaction --prefer-dist \\\n && chown -R www-data:www-data /var/www/html\nEXPOSE 80\n")
}

func composeFile(fw registry.Framework) string {
	ports := "8080:80"
	if dockerProfiles[fw.ID].kind == DOCKER_NODE {
		ports = "3000:3000"
	}
	return "services:\n  app:\n    build: .\n    ports:\n      - \"" + ports + "\"\n"
}

func dockerignore(fw registry.Framework) string {
	out := ".git\n.env\n.env.*\nnode_modules\n"
	if fw.Ecosystem == "php" {
		return out + "vendor\n"
	}
	return out + "dist\nbuild\n.output\n.next\n"
}

// devcontainer opens the project in the official Dev Container image of its
// ecosystem.
func devcontainer(name string, fw registry.Framework, pm packagemanager.PM) string {
	image := "mcr.microsoft.com/devcontainers/javascript-node:24"
	install := pm.String() + " install"
	var features []string
	switch {
	case fw.Ecosystem == "php":
		image = "mcr.microsoft.com/devcontainers/php:8.5"
		install = "composer install"
		if dockerProfiles[fw.ID].assets {
			features = append(features, `"ghcr.io/devcontainers/features/node:1": {}`)
			install += " && npm install"
		}
	case pm == packagemanager.Bun:
		install = "npm install -g bun && bun install"
	case pm == packagemanager.PNPM || pm == packagemanager.Yarn:
		install = "corepack enable && " + install
	}
	if fw.ID == "tauri" {
		features = append(features, `"ghcr.io/devcontainers/features/rust:1": {}`)
	}
	out := "{\n  \"name\": " + quote(name) + ",\n  \"image\": " + quote(image) + ",\n"
	if len(features) > 0 {
		out += "  \"features\": {\n    " + strings.Join(features, ",\n    ") + "\n  },\n"
	}
	return out + "  \"postCreateCommand\": " + quote(install) + "\n}\n"
}

func quoteArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = quote(a)
	}
	return strings.Join(quoted, ", ")
}

func quote(s string) string { return fmt.Sprintf("%q", s) }
