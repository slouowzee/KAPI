<p align="center">
  <img src=".github/assets/logo.svg" alt="KAPI - Keep Accelerating Project Initialization" width="600" />
</p>

Are you wondering what KAPI is? Well, if I tried to enumerate every single feature it offers, this README would weigh at least 10MB... But to keep it short: KAPI is an interactive TUI that scaffolds and configures projects based entirely on your preferences. You choose what you want, and KAPI does it for you!

<p align="center">
  <a href="https://github.com/slouowzee/kapi/releases"><img src="https://img.shields.io/github/v/release/slouowzee/kapi?style=flat-square&color=success" alt="Latest Release"></a>
  <a href="https://github.com/slouowzee/kapi/stargazers"><img src="https://img.shields.io/github/stars/slouowzee/kapi?style=flat-square&color=blue" alt="GitHub stars"></a>
  <a href="https://github.com/slouowzee/kapi/network/members"><img src="https://img.shields.io/github/forks/slouowzee/kapi?style=flat-square&color=blue" alt="GitHub forks"></a>
  <a href="https://github.com/slouowzee/kapi/issues"><img src="https://img.shields.io/github/issues/slouowzee/kapi?style=flat-square&color=blue" alt="GitHub issues"></a>
</p>

---

<p align="center">
  <img src=".github/assets/demo.gif" alt="KAPI in action" width="800" />
</p>

## Features

- **Available Environments**: Out-of-the-box support for **JavaScript/TypeScript** and **PHP**, automatically handling their specific package managers (`npm`, `bun`, `composer`, etc.).
- **Package Browser**: Real-time dependency search (npm, packagist) directly from your terminal, complete with GitHub stars and popularity metrics.
- **Git & CI Workflows**: Automated `git init`, smart `.gitignore` generation, GitHub or GitLab repository creation, and tailored CI/CD workflows (GitHub Actions / GitLab CI).
- **Persistent Configuration**: Save your defaults and tokens via the CLI for faster scaffolding next time.

## Installation

**Homebrew (macOS / Linux)**
```bash
brew install slouowzee/kapi/kapi
```

**Scoop (Windows)**
```powershell
scoop bucket add slouowzee https://github.com/slouowzee/scoop-bucket.git
scoop install kapi
```

**AUR (Arch Linux)**
```bash
yay -S kapi-bin
```

**Or via script**
Download and install the latest binary automatically:
```bash
curl -fsSL https://raw.githubusercontent.com/slouowzee/kapi/main/install.sh | bash
```


## Usage

Run `kapi` in your terminal and follow the prompts:

```bash
kapi
```

### Keybindings
- `Up` / `Down` or `k` / `j`: Move up and down lists
- `Left` / `Right` or `h` / `l`: Toggle options on the same line
- `Space`: Select or unselect a package
- `Enter`: Confirm and move to the next step
- `Esc`: Go back a step
- `q`: Quit

### CLI Configuration

You can use KAPI commands to save your preferences for future runs:

```bash
# Add a GitHub token to access git automated features on KAPI
kapi config github.token "ghp_your_token_here"

# Add a GitLab token (api scope) to create gitlab.com projects
kapi config gitlab.token "glpat-your_token_here"

# Set a default JS package manager
kapi config package.manager "bun"

# Read a saved config value
kapi config github.token
```

The tokens and the default package manager can also be changed from the **Settings** screen. The `GITHUB_TOKEN` and `GITLAB_TOKEN` environment variables take precedence over the saved tokens.

### Extra files

After the git step, the wizard offers optional files, all written before the first commit: a `LICENSE` (MIT, Apache-2.0 or GPL-3.0, text from the GitHub licenses API), Dependabot or Renovate, `README.md` and `.gitattributes` (both only if the framework did not create one), `.nvmrc`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, `CODEOWNERS`, a release-please workflow, Docker files (`Dockerfile`, `compose.yaml`, `.dockerignore`; web frameworks only, not React Native, Expo, Tauri or Electron) and a `.devcontainer`. Names and emails come from your git identity, the `CODEOWNERS` login from your GitHub or GitLab token.

### Presets and scripted projects

On the summary screen, **Save as preset** stores your choices (framework, packages, package manager, git, CI, extra files) under a name. Replay it from **Start from a preset** on the home screen, or without the wizard:

```bash
# From a preset, without confirmation
kapi new my-api --preset api -y

# Print the steps that would run, run nothing
kapi new my-api --preset api --dry-run

# From flags only; flags also override a preset
kapi new my-app --framework nextjs --pm pnpm --pkg zod,clsx --git --remote github-private --ci github \
  --license mit --updates dependabot --extras readme,nvmrc,security

# List / remove presets
kapi preset
kapi preset rm api
```

In the wizard, press `p` on the summary screen for the same list of steps. Run `kapi new --help` for every flag. Frameworks whose initializer asks questions (create-next-app, create-vite…) still ask them in the terminal. On failure, created files are kept.

### Freezing package versions

Pin a package to a version so KAPI installs it every time you pick it:

```bash
# Choose the version interactively
kapi freeze zod

# Or give it directly
kapi freeze laravel/framework@11.0.0

# List frozen packages / unfreeze one
kapi freeze
kapi unfreeze zod
```

### Shell integration

KAPI can `cd` into the project it just created. The install script sets this up for you; with Homebrew, Scoop or AUR, add it to your shell configuration:

```bash
# bash / zsh (~/.bashrc or ~/.zshrc)
eval "$(kapi shell-init zsh)"

# fish (~/.config/fish/config.fish)
kapi shell-init fish | source
```

For Nushell and PowerShell, run `kapi shell-init --help`.

### Checking your setup

`kapi doctor` checks everything KAPI relies on before you start the wizard: the tools in your `PATH` (git, node, package managers, php, composer, symfony, laravel, cargo) with their versions, your git identity, the config file, the GitHub and GitLab tokens and their scopes, and the shell integration. It exits with status 1 when a check fails.

```bash
kapi doctor
```


---

## Our Amazing Contributors

A massive thank you to everyone who helps make KAPI better! 

<a href="https://github.com/slouowzee/kapi/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=slouowzee/kapi" alt="KAPI Contributors" />
</a>
