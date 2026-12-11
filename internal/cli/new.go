package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/scaffold"
	"github.com/slouowzee/kapi/tui/styles"
)

// newRequest is a parsed `kapi new` command line.
type newRequest struct {
	dir string
	sel preset.Selection
	yes bool
	// dryRun prints the steps instead of running them.
	dryRun bool
}

const newUsage = `Usage: kapi new <dir> [flags]

Scaffolds a project without the wizard. Flags override the preset.

  --preset <name>        start from a saved preset (kapi preset lists them)
  --framework <id>       framework ID, e.g. nextjs, laravel
  --options <list>       framework options, comma-separated, e.g. src-dir
                         (or none)
  --framework-version <cycle>
                         release cycle, e.g. 7.4 or 12 (default: latest)
  --pkg <name[@ver]>     add a package; repeat it or separate with commas
  --pm <name>            npm, pnpm, yarn or bun (JS only)
  --git                  initialize a git repository
  --gitignore            merge the universal .gitignore
  --commit               make the initial commit (default true)
  --remote <value>       github-private, github-public, gitlab-private,
                         gitlab-public, none or a remote URL
  --https                use the HTTPS URL of the created repository
  --repo-name <name>     created repository name (default: the directory name)
  --collab               add CONTRIBUTING.md and issue/PR templates
  --ci <name>            github, gitlab or none
  --license <key>        mit, apache-2.0, gpl-3.0 or none
  --updates <bot>        dependabot, renovate or none
  --extras <list>        extra files, comma-separated: readme, gitattributes,
                         nvmrc, security, coc, codeowners, release, docker,
                         devcontainer (or none)
  -y, --yes              scaffold without asking for confirmation
  --dry-run              print the steps that would run, run nothing

Booleans take =false to turn off what a preset turns on, e.g. --git=false.
`

func HandleNew(args []string) {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Print(newUsage)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fail("could not load config: %v", err)
	}
	req, err := parseNew(args, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, styles.ErrorStyle.Render("Error: "+err.Error()))
		fmt.Fprintln(os.Stderr, styles.DimStyle.Render("Run kapi new --help for the flags."))
		os.Exit(2)
	}
	s := req.sel

	fmt.Print(newPlan(req))

	ctx := context.Background()
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	issues := scaffold.Preflight(pctx, req.dir, s.Framework, s.Git, s.PM, len(s.Packages) > 0)
	issues = append(issues, scaffold.ExtrasPreflight(req.dir, s.Framework, s.Git, s.PM, s.Extras)...)
	cancel()
	for _, issue := range issues {
		if issue.Blocking {
			fmt.Println("  " + styles.ErrorStyle.Render("✗ "+issue.Message))
		} else {
			fmt.Println("  " + styles.SubtitleStyle.Render("! "+issue.Message))
		}
	}
	steps := scaffold.Plan(req.dir, s.Framework, s.Packages, s.Git, s.PM, s.Extras)
	if req.dryRun {
		if len(issues) > 0 {
			fmt.Println()
		}
		fmt.Print(stepList(steps))
		if scaffold.HasBlocking(issues) {
			os.Exit(1)
		}
		return
	}
	if scaffold.HasBlocking(issues) {
		os.Exit(1)
	}

	if !req.yes {
		ok, err := confirm(os.Stdin)
		if err != nil {
			fail("%v", err)
		}
		if !ok {
			fmt.Println(styles.DimStyle.Render("  Cancelled."))
			return
		}
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	err = runSteps(ctx, steps, os.Stdout)
	stop()
	scaffold.StopRunningCommands()
	if err != nil {
		fmt.Fprintln(os.Stderr, styles.ErrorStyle.Render("✗ "+err.Error()))
		fmt.Fprintln(os.Stderr, styles.DimStyle.Render("  Created files were kept in "+req.dir))
		os.Exit(1)
	}
	fmt.Println(styles.SuccessStyle.Render("✓ Project ready in " + req.dir))
}

func fail(format string, args ...any) {
	fmt.Fprintln(os.Stderr, styles.ErrorStyle.Render("Error: "+fmt.Sprintf(format, args...)))
	os.Exit(1)
}

// parseNew turns the command line into the selection the scaffold runs:
// the preset first, then every flag given on top of it.
func parseNew(args []string, cfg config.Config) (newRequest, error) {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	presetName := fs.String("preset", "", "")
	framework := fs.String("framework", "", "")
	pm := fs.String("pm", "", "")
	gitInit := fs.Bool("git", false, "")
	gitignore := fs.Bool("gitignore", false, "")
	commit := fs.Bool("commit", true, "")
	remote := fs.String("remote", "", "")
	https := fs.Bool("https", false, "")
	repoName := fs.String("repo-name", "", "")
	collab := fs.Bool("collab", false, "")
	ci := fs.String("ci", "", "")
	license := fs.String("license", "", "")
	updates := fs.String("updates", "", "")
	extraFiles := fs.String("extras", "", "")
	options := fs.String("options", "", "")
	fwVersion := fs.String("framework-version", "", "")
	var yes bool
	dryRun := fs.Bool("dry-run", false, "")
	fs.BoolVar(&yes, "yes", false, "")
	fs.BoolVar(&yes, "y", false, "")
	var pkgs []string
	fs.Func("pkg", "", func(v string) error {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				pkgs = append(pkgs, p)
			}
		}
		return nil
	})

	// NOTE: flag stops at the first positional argument; parsing the rest
	// again lets the directory sit anywhere on the line.
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return newRequest{}, err
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(positional) != 1 {
		return newRequest{}, errors.New("expected exactly one directory")
	}
	dir, err := filepath.Abs(positional[0])
	if err != nil {
		return newRequest{}, fmt.Errorf("resolve %s: %w", positional[0], err)
	}

	p := config.Preset{Git: config.PresetGit{InitialCommit: true}}
	if *presetName != "" {
		var ok bool
		if p, ok = cfg.Presets[*presetName]; !ok {
			return newRequest{}, fmt.Errorf("unknown preset %q", *presetName)
		}
	}

	var remoteURL string
	var flagErr error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "framework":
			p.Framework = *framework
		case "framework-version":
			p.FrameworkVersion = strings.TrimSpace(*fwVersion)
		case "options":
			p.Options = nil
			for _, o := range strings.Split(*options, ",") {
				if o = strings.TrimSpace(o); o != "" && o != "none" {
					p.Options = append(p.Options, o)
				}
			}
		case "pm":
			if packagemanager.Parse(*pm) == packagemanager.None {
				flagErr = fmt.Errorf("unknown package manager %q", *pm)
			}
			p.PackageManager = *pm
		case "git":
			p.Git.Init = *gitInit
		case "gitignore":
			p.Git.Gitignore = *gitignore
		case "commit":
			p.Git.InitialCommit = *commit
		case "https":
			p.Git.HTTPS = *https
		case "collab":
			p.Git.Collab = *collab
		case "ci":
			switch *ci {
			case "github", "gitlab":
				p.Git.CI = *ci
			case "none":
				p.Git.CI = ""
			default:
				flagErr = fmt.Errorf("unknown CI %q: use github, gitlab or none", *ci)
			}
		case "license":
			if *license == "none" {
				*license = ""
			}
			if !extras.ValidLicense(*license) {
				flagErr = fmt.Errorf("unknown license %q: use mit, apache-2.0, gpl-3.0 or none", *license)
			}
			p.Extras.License = *license
		case "updates":
			if *updates == "none" {
				*updates = ""
			}
			if !extras.ValidUpdates(*updates) {
				flagErr = fmt.Errorf("unknown update bot %q: use dependabot, renovate or none", *updates)
			}
			p.Extras.Updates = *updates
		case "extras":
			if err := p.Extras.SetFiles(*extraFiles); err != nil {
				flagErr = err
			}
		case "remote":
			switch {
			case preset.ValidRemote(*remote):
				p.Git.Remote = *remote
			case *remote == "none":
				p.Git.Remote = ""
			default:
				p.Git.Remote = ""
				remoteURL = *remote
			}
		}
	})
	if flagErr != nil {
		return newRequest{}, flagErr
	}
	if p.Framework == "" {
		return newRequest{}, errors.New("no framework: pass --framework <id> or --preset <name>")
	}
	for _, spec := range pkgs {
		name, version := splitPackageSpec(spec)
		p.Packages = append(p.Packages, config.PresetPackage{Name: name, Version: version})
	}

	sel, err := preset.Resolve(p, dir)
	if err != nil {
		return newRequest{}, err
	}
	if sel.Framework.PackageManager != "" {
		sel.PM = packagemanager.Parse(sel.Framework.PackageManager)
	}
	if sel.Framework.Ecosystem == "js" && sel.PM == packagemanager.None {
		sel.PM = packagemanager.Parse(cfg.PackageManager)
		if sel.PM == packagemanager.None {
			sel.PM = packagemanager.NPM
		}
	}
	applyFrozenVersions(sel.Packages, sel.Framework.Ecosystem, cfg)

	repoExists := sel.Git.InitLocal || sel.Git.HasExistingGit
	if remoteURL != "" && repoExists && !sel.Git.HasExistingRemote {
		sel.Git.RemoteURL = remoteURL
		sel.Git.RemoteHost = gitconfig.InferRemoteHost(remoteURL)
	}
	if sel.Git.CreatesRepo() {
		sel.Git.RepoName = *repoName
	}

	return newRequest{dir: dir, sel: sel, yes: yes, dryRun: *dryRun}, nil
}

// splitPackageSpec splits "name@version" (npm, scoped names included) or
// "vendor/name:version" (composer).
func splitPackageSpec(spec string) (name, version string) {
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i], spec[i+1:]
	}
	if i := strings.LastIndex(spec, ":"); i > 0 {
		return spec[:i], spec[i+1:]
	}
	return spec, ""
}

// applyFrozenVersions pins the packages given without a version to their
// frozen version, as the Packages screen does.
func applyFrozenVersions(pkgs []packages.Package, eco string, cfg config.Config) {
	registry := "npm"
	if eco == "php" {
		registry = "packagist"
	}
	for i := range pkgs {
		if pkgs[i].PinnedVersion != "" {
			continue
		}
		for _, f := range cfg.FreezeVersionPackages[registry] {
			if f.Name == pkgs[i].Name {
				pkgs[i].PinnedVersion = f.Version
			}
		}
	}
}

func newPlan(req newRequest) string {
	s := req.sel
	var sb strings.Builder
	row := func(label, value string) {
		fmt.Fprintf(&sb, "  %s%s\n", styles.MutedStyle.Render(fmt.Sprintf("%-17s", label)), value)
	}
	sb.WriteString("  " + styles.TitleStyle.Render("New project") + "\n")
	row("Directory", req.dir)
	row("Framework", s.Framework.Label())
	names := make([]string, len(s.Packages))
	for i, p := range s.Packages {
		names[i] = p.Name
		if p.PinnedVersion != "" {
			names[i] += "@" + p.PinnedVersion
		}
	}
	if len(names) == 0 {
		names = []string{"none"}
	}
	row("Packages", strings.Join(names, ", "))
	row("Git", s.Git.Summary())
	row("Extra files", s.Extras.Summary())
	if s.Framework.Ecosystem == "js" {
		row("Package manager", s.PM.String())
	}
	return sb.String() + "\n"
}

// confirm asks before scaffolding. Input that ends without an answer (no
// terminal, /dev/null) is an error: --yes is the way to skip the question.
func confirm(in io.Reader) (bool, error) {
	fmt.Print("  Scaffold this project? [y/N] ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		fmt.Println()
		return false, errors.New("no answer on stdin: pass --yes to scaffold without confirmation")
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// stepList numbers the steps as runSteps would announce them.
func stepList(steps []scaffold.Step) string {
	var sb strings.Builder
	sb.WriteString("  " + styles.SubtitleStyle.Render("Steps that would run") + "\n")
	for i, step := range steps {
		fmt.Fprintf(&sb, "  %s %s\n", styles.MutedStyle.Render(fmt.Sprintf("%2d.", i+1)), step.Label)
	}
	return sb.String()
}

// runSteps runs the plan in order and stops at the first failure.
// Interactive initializers get the terminal; streamed output is indented.
func runSteps(ctx context.Context, steps []scaffold.Step, out io.Writer) error {
	for i, step := range steps {
		_, _ = fmt.Fprintf(out, "%s %s\n", styles.TitleStyle.Render(fmt.Sprintf("[%d/%d]", i+1, len(steps))), step.Label)
		var err error
		switch {
		case step.StreamFn != nil:
			err = step.StreamFn(ctx, func(line string) {
				_, _ = fmt.Fprintln(out, "      "+styles.DimStyle.Render(line))
			})
		case step.Fn != nil:
			err = step.Fn()
		case step.Cmd != nil:
			step.Cmd.Stdin, step.Cmd.Stdout, step.Cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			err = step.Cmd.Run()
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("%s: %w", step.Label, err)
		}
	}
	return nil
}
