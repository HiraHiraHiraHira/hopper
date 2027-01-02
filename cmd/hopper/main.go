package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hopper/internal/catalog"
	"hopper/internal/comfy"
	"hopper/internal/config"
	"hopper/internal/gpu"
	"hopper/internal/inbox"
	"hopper/internal/ingest"
	"hopper/internal/mcp"
	"hopper/internal/project"
	"hopper/internal/workflow"
	"hopper/recipes"
)

var version = "0.1.4"

func loadAllRecipes(cfg config.Config) ([]workflow.Recipe, error) {
	builtin, _ := recipes.LoadBuiltin()
	dirs := append([]string{cfg.RecipesDir}, cfg.ExtraRecipesDirs...)
	userRecs, _ := workflow.LoadAll(dirs)
	for i := range userRecs {
		userRecs[i].Source = "user"
	}
	return workflow.MergeRecipes(builtin, userRecs), nil
}

type paramList []string

func (p *paramList) String() string { return strings.Join(*p, ", ") }
func (p *paramList) Set(v string) error {
	*p = append(*p, v)
	return nil
}

func parseParamFlags(raw []string) map[string]any {
	out := map[string]any{}
	for _, item := range raw {
		idx := strings.Index(item, "=")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(item[:idx])
		v := strings.TrimSpace(item[idx+1:])
		if v == "true" {
			out[k] = true
		} else if v == "false" {
			out[k] = false
		} else if iv, err := strconv.ParseInt(v, 10, 64); err == nil {
			out[k] = iv
		} else if fv, err := strconv.ParseFloat(v, 64); err == nil {
			out[k] = fv
		} else {
			out[k] = v
		}
	}
	return out
}

func printJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

func usage() {
	fmt.Printf(`hopper %s — Local-first creative studio & agent-native workflow queue

Usage:
  hopper status [--json]
  hopper init [--force] [--discover] [--no-discover]
  hopper recipes list [--json]
  hopper recipes show <id> [--json]
  hopper recipes register --workflow <file.json> [--schema <schema.json>] [--id <id>] [--name <name>] [--propose] [--json]
  hopper draft push --recipe <id> --title <title> [--param k=v ...] [--project <slug>] [--note <text>] [--from <sender>] [--json]
  hopper inbox list [--status all|pending|done] [--json]
  hopper run <recipe-id> [--param k=v ...] [--project <slug>] [--source-asset <id>] [--release-vram] [--json]
  hopper runner list [--json]
  hopper runner run <runner-id> [--param k=v ...] [--project <slug>] [--source-asset <id>] [--json]
  hopper vram release [--keep <service-key>] [--force] [--json]
  hopper projects list [--json]
  hopper projects create <slug> [--name <name>] [--desc <text>] [--json]
  hopper projects assets <slug> [--json]
  hopper loras list [--arch <arch>] [--query <text>] [--json]
  hopper inspect <file...> [--offline] [--json]
  hopper import <file> [--root <dir>] [--subdir <rel>] [--conflict abort|skip|overwrite] [--trash-source] [--json]
  hopper mcp
`, version)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(0)
	}
	cmd := strings.ToLower(os.Args[1])
	args := os.Args[2:]

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load error: %v\n", err)
		os.Exit(1)
	}
	inboxStore := inbox.NewStore(cfg.InboxDir)
	projStore := project.NewStore(cfg.ProjectsDir)

	switch cmd {
	case "-h", "--help", "help":
		usage()
	case "-v", "--version", "version":
		fmt.Println("hopper", version)

	case "init":
		fs := flag.NewFlagSet("init", flag.ExitOnError)
		force := fs.Bool("force", false, "Overwrite existing config.json")
		discover := fs.Bool("discover", false, "Auto-discover ComfyUI & model paths and merge into existing config.json")
		noDiscover := fs.Bool("no-discover", false, "Skip auto-discovery on first init")
		_ = fs.Parse(args)
		p := config.ConfigPath()
		_, existsErr := os.Stat(p)
		if existsErr == nil && !*force && !*discover {
			fmt.Printf("Config already exists: %s (use --discover to merge detected paths, or --force to reset)\n", p)
			return
		}
		var target config.Config
		if *force || existsErr != nil {
			target = config.Default()
		} else {
			target = cfg
		}
		if !*noDiscover {
			disc := config.DiscoverEnvironment()
			var added int
			target, added = config.ApplyDiscovery(target, disc)
			for _, note := range disc.Notes {
				fmt.Println(" ", note)
			}
			if added > 0 {
				fmt.Printf("Auto-discovered and merged %d local path(s).\n", added)
			}
		}
		if err := config.Save(target); err != nil {
			fmt.Fprintf(os.Stderr, "failed to save config: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Saved Hopper workspace config at %s\n", p)

	case "status":
		fs := flag.NewFlagSet("status", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(args)
		gpuSt, procs := gpu.QueryGPU(cfg.MinFreeVRAMMiB)
		recs, _ := loadAllRecipes(cfg)
		comfyOK := comfy.NewClient(cfg.ComfyURL).Ping()
		payload := map[string]any{
			"version":       version,
			"config_path":   config.ConfigPath(),
			"comfy_url":     cfg.ComfyURL,
			"comfy_online":  comfyOK,
			"gpu":           gpuSt,
			"gpu_processes": procs,
			"recipes_count": len(recs),
			"runners_count": len(cfg.Runners),
			"pending_inbox": inboxStore.PendingCount(),
		}
		if *asJSON {
			printJSON(payload)
			return
		}
		fmt.Printf("Hopper %s | Config: %s\n", version, config.ConfigPath())
		fmt.Printf("ComfyUI: %s (online=%v) | Recipes: %d | Pending Inbox: %d\n", cfg.ComfyURL, comfyOK, len(recs), inboxStore.PendingCount())
		if gpuSt.OK {
			fmt.Printf("GPU: %s | VRAM: %d / %d MiB (%.1f%%) | Temp: %d°C\n", gpuSt.GPUName, gpuSt.UsedMiB, gpuSt.TotalMiB, gpuSt.UsedPct, gpuSt.TempC)
		}

	case "recipes":
		handleRecipes(cfg, inboxStore, args)

	case "draft":
		handleDraft(inboxStore, args)

	case "inbox":
		handleInbox(inboxStore, args)

	case "projects":
		handleProjects(projStore, args)

	case "loras":
		handleLoras(cfg, args)

	case "inspect":
		handleInspect(cfg, args)

	case "import":
		handleImport(cfg, args)

	case "run":
		handleRun(cfg, inboxStore, projStore, args)

	case "runner", "runners":
		handleRunner(cfg, inboxStore, projStore, args)

	case "vram":
		handleVRAM(cfg, args)

	case "mcp":
		q := gpu.NewQueue(
			func() config.Config {
				c, _ := config.Load()
				return c
			},
			func() []workflow.Recipe {
				c, _ := config.Load()
				r, _ := loadAllRecipes(c)
				return r
			},
			inboxStore,
			projStore,
			nil,
		)
		eng := &mcp.Engine{
			GetConfig: func() config.Config {
				c, _ := config.Load()
				return c
			},
			LoadRecipes: func() ([]workflow.Recipe, error) {
				c, _ := config.Load()
				return loadAllRecipes(c)
			},
			InboxStore:   inboxStore,
			ProjectStore: projStore,
			Queue:        q,
		}
		if err := mcp.ServeStdio(os.Stdin, os.Stdout, eng); err != nil {
			fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		usage()
		os.Exit(2)
	}
}

func handleRecipes(cfg config.Config, inboxStore *inbox.Store, args []string) {
	if len(args) == 0 {
		args = []string{"list"}
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("recipes list", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest)
		recs, _ := loadAllRecipes(cfg)
		if *asJSON {
			out := make([]map[string]any, 0, len(recs))
			for _, r := range recs {
				out = append(out, map[string]any{
					"id":          r.Schema.ID,
					"name":        r.Schema.Name,
					"category":    r.Schema.Category,
					"arch":        r.Schema.Arch,
					"source":      r.Source,
					"description": r.Schema.Description,
				})
			}
			printJSON(map[string]any{"recipes": out, "count": len(out)})
			return
		}
		for _, r := range recs {
			fmt.Printf("%-22s %-8s %-12s %s (%s)\n", r.Schema.ID, r.Schema.Category, r.Schema.Arch, r.Schema.Name, r.Source)
		}
	case "show":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "usage: hopper recipes show <id> [--json]")
			os.Exit(2)
		}
		id := rest[0]
		recs, _ := loadAllRecipes(cfg)
		for _, r := range recs {
			if r.Schema.ID == id {
				printJSON(r.Schema)
				return
			}
		}
		fmt.Fprintf(os.Stderr, "recipe not found: %s\n", id)
		os.Exit(1)
	case "register":
		fs := flag.NewFlagSet("recipes register", flag.ExitOnError)
		wfPath := fs.String("workflow", "", "Path to ComfyUI workflow_api.json")
		scPath := fs.String("schema", "", "Optional path to schema.json (auto-inferred if omitted)")
		id := fs.String("id", "", "Recipe ID")
		name := fs.String("name", "", "Recipe display name")
		propose := fs.Bool("propose", false, "Push to human Inbox for review instead of installing directly")
		from := fs.String("from", "agent:cli", "Sender identity")
		note := fs.String("note", "", "Note explaining this workflow")
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest)
		if *wfPath == "" {
			fmt.Fprintln(os.Stderr, "--workflow is required")
			os.Exit(2)
		}
		wfRaw, err := os.ReadFile(*wfPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read workflow error: %v\n", err)
			os.Exit(1)
		}
		var wf map[string]any
		if err := json.Unmarshal(wfRaw, &wf); err != nil {
			fmt.Fprintf(os.Stderr, "invalid workflow JSON: %v\n", err)
			os.Exit(1)
		}
		var sc workflow.Schema
		if *scPath != "" {
			sb, err := os.ReadFile(*scPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "read schema error: %v\n", err)
				os.Exit(1)
			}
			if err := json.Unmarshal(sb, &sc); err != nil {
				fmt.Fprintf(os.Stderr, "invalid schema JSON: %v\n", err)
				os.Exit(1)
			}
		} else {
			stem := strings.TrimSuffix(filepath.Base(*wfPath), filepath.Ext(*wfPath))
			rid := *id
			if rid == "" {
				rid = stem
			}
			rname := *name
			if rname == "" {
				rname = stem
			}
			sc = workflow.InferSchema(rid, rname, wf)
		}
		if *id != "" {
			sc.ID = *id
		}
		if *name != "" {
			sc.Name = *name
		}
		if *propose {
			it, err := inboxStore.Push(inbox.Item{
				Kind:             "recipe_proposal",
				Title:            "新配方提案：" + sc.Name,
				From:             *from,
				Note:             *note,
				RecipeID:         sc.ID,
				ProposedSchema:   &sc,
				ProposedWorkflow: wf,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "push proposal error: %v\n", err)
				os.Exit(1)
			}
			if *asJSON {
				printJSON(it)
			} else {
				fmt.Printf("Proposed recipe %s to Inbox (%s)\n", sc.ID, it.ID)
			}
			return
		}
		rec, err := workflow.SaveRecipe(cfg.RecipesDir, sc, wf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "save recipe error: %v\n", err)
			os.Exit(1)
		}
		if *asJSON {
			printJSON(map[string]any{"registered": true, "id": rec.Schema.ID, "dir": rec.Dir})
		} else {
			fmt.Printf("Registered recipe %s at %s\n", rec.Schema.ID, rec.Dir)
		}
	}
}

func handleDraft(inboxStore *inbox.Store, args []string) {
	if len(args) > 0 && strings.ToLower(args[0]) == "push" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("draft push", flag.ExitOnError)
	recipeID := fs.String("recipe", "", "Recipe ID")
	title := fs.String("title", "", "Draft title")
	projectSlug := fs.String("project", "", "Target project slug")
	from := fs.String("from", "agent:cli", "Sender identity")
	note := fs.String("note", "", "Design note or rationale")
	asJSON := fs.Bool("json", false, "Output JSON")
	var params paramList
	fs.Var(&params, "param", "Recipe parameter key=value (repeatable)")
	_ = fs.Parse(args)

	if *recipeID == "" {
		fmt.Fprintln(os.Stderr, "--recipe is required")
		os.Exit(2)
	}
	it, err := inboxStore.Push(inbox.Item{
		Kind:        "draft",
		Title:       *title,
		From:        *from,
		Note:        *note,
		RecipeID:    *recipeID,
		ProjectSlug: *projectSlug,
		Params:      parseParamFlags(params),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "push draft error: %v\n", err)
		os.Exit(1)
	}
	if *asJSON {
		printJSON(it)
	} else {
		fmt.Printf("Pushed draft %s (%s) to Hopper Inbox\n", it.ID, it.Title)
	}
}

func handleInbox(inboxStore *inbox.Store, args []string) {
	if len(args) > 0 && strings.ToLower(args[0]) == "list" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("inbox list", flag.ExitOnError)
	status := fs.String("status", "all", "Filter by status")
	asJSON := fs.Bool("json", false, "Output JSON")
	_ = fs.Parse(args)
	items, err := inboxStore.List(*status)
	if err != nil {
		fmt.Fprintf(os.Stderr, "inbox list error: %v\n", err)
		os.Exit(1)
	}
	if *asJSON {
		printJSON(map[string]any{"items": items, "count": len(items)})
		return
	}
	for _, it := range items {
		fmt.Printf("%-26s %-9s %-14s %-18s %s\n", it.ID, it.Status, it.From, it.RecipeID, it.Title)
	}
}

func handleProjects(projStore *project.Store, args []string) {
	if len(args) == 0 {
		args = []string{"list"}
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("projects list", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest)
		list, _ := projStore.List()
		if *asJSON {
			printJSON(map[string]any{"projects": list, "count": len(list)})
			return
		}
		for _, p := range list {
			fmt.Printf("%-20s %3d assets   %s\n", p.Slug, len(p.Assets), p.Name)
		}
	case "create":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "usage: hopper projects create <slug> [--name ...] [--desc ...] [--json]")
			os.Exit(2)
		}
		slug := rest[0]
		fs := flag.NewFlagSet("projects create", flag.ExitOnError)
		name := fs.String("name", slug, "Project name")
		desc := fs.String("desc", "", "Project description")
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest[1:])
		p, err := projStore.Create(slug, *name, *desc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "create project error: %v\n", err)
			os.Exit(1)
		}
		if *asJSON {
			printJSON(p)
		} else {
			fmt.Printf("Created project %s (%s)\n", p.Slug, p.Name)
		}
	case "assets":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "usage: hopper projects assets <slug> [--json]")
			os.Exit(2)
		}
		slug := rest[0]
		fs := flag.NewFlagSet("projects assets", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest[1:])
		p, err := projStore.Get(slug)
		if err != nil {
			fmt.Fprintf(os.Stderr, "project not found: %v\n", err)
			os.Exit(1)
		}
		if *asJSON {
			printJSON(p)
			return
		}
		for _, a := range p.Assets {
			fmt.Printf("%-24s %-9s %-18s %s\n", a.ID, a.Stage, a.RecipeID, a.Path)
		}
	}
}

func handleLoras(cfg config.Config, args []string) {
	if len(args) > 0 && strings.ToLower(args[0]) == "list" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("loras list", flag.ExitOnError)
	arch := fs.String("arch", "", "Filter architecture")
	query := fs.String("query", "", "Search text")
	asJSON := fs.Bool("json", false, "Output JSON")
	_ = fs.Parse(args)
	snap := catalog.ScanCatalog(cfg)
	out := make([]catalog.LoraEntry, 0, len(snap.Loras))
	for _, lr := range snap.Loras {
		if *arch != "" && !strings.Contains(strings.ToLower(lr.Arch), strings.ToLower(*arch)) {
			continue
		}
		if *query != "" && !strings.Contains(strings.ToLower(lr.Name+" "+lr.Summary), strings.ToLower(*query)) {
			continue
		}
		out = append(out, lr)
	}
	if *asJSON {
		printJSON(map[string]any{"loras": out, "count": len(out)})
		return
	}
	for _, lr := range out {
		fmt.Printf("%-14s %6.1f MB   %s\n", lr.Arch, lr.SizeMB, lr.ComfyName)
	}
}

func handleRun(cfg config.Config, inboxStore *inbox.Store, projStore *project.Store, args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hopper run <recipe-id> [--param k=v ...] [--project slug] [--source-asset id] [--release-vram] [--json]")
		os.Exit(2)
	}
	recipeID := args[0]
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	projectSlug := fs.String("project", "", "Target project slug for lineage")
	sourceAsset := fs.String("source-asset", "", "Source asset ID for lineage")
	releaseVRAM := fs.Bool("release-vram", false, "Release ComfyUI VRAM immediately after job finishes")
	asJSON := fs.Bool("json", false, "Output JSON")
	var params paramList
	fs.Var(&params, "param", "Recipe parameter key=value (repeatable)")
	_ = fs.Parse(args[1:])

	q := gpu.NewQueue(
		func() config.Config { return cfg },
		func() []workflow.Recipe {
			r, _ := loadAllRecipes(cfg)
			return r
		},
		inboxStore,
		projStore,
		func(snap gpu.QueueSnapshot) {
			if !*asJSON && snap.Running != nil {
				fmt.Fprintf(os.Stderr, "\r[%3d%%] %s   ", snap.Running.Percent, snap.Running.Stage)
			}
		},
	)
	_, doneCh := q.Enqueue(gpu.JobRequest{
		Kind:             "recipe",
		RecipeID:         recipeID,
		Title:            recipeID,
		Params:           parseParamFlags(params),
		ProjectSlug:      *projectSlug,
		SourceAssetID:    *sourceAsset,
		CreatedBy:        "cli",
		ReleaseVRAMAfter: *releaseVRAM,
	})
	res := <-doneCh
	if !*asJSON {
		fmt.Fprintln(os.Stderr)
	}
	if *asJSON {
		printJSON(res)
	} else if res.Status != "done" {
		fmt.Fprintf(os.Stderr, "Run failed: %s\n", res.Error)
		os.Exit(1)
	} else {
		fmt.Printf("Done in %.2fs (seed=%d):\n", res.ElapsedSec, res.Seed)
		for _, p := range res.Outputs {
			fmt.Println(" ", p)
		}
	}
}

func handleRunner(cfg config.Config, inboxStore *inbox.Store, projStore *project.Store, args []string) {
	if len(args) == 0 {
		args = []string{"list"}
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("runner list", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "Output JSON")
		_ = fs.Parse(rest)
		if *asJSON {
			printJSON(map[string]any{"runners": cfg.Runners, "count": len(cfg.Runners)})
			return
		}
		for _, rn := range cfg.Runners {
			fmt.Printf("%-20s %-10s %s\n", rn.ID, rn.Category, rn.Name)
		}
	case "run":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "usage: hopper runner run <runner-id> [--param k=v ...] [--project slug] [--source-asset id] [--json]")
			os.Exit(2)
		}
		runnerID := rest[0]
		fs := flag.NewFlagSet("runner run", flag.ExitOnError)
		projectSlug := fs.String("project", "", "Target project slug for lineage")
		sourceAsset := fs.String("source-asset", "", "Source asset ID for lineage")
		asJSON := fs.Bool("json", false, "Output JSON")
		var params paramList
		fs.Var(&params, "param", "Runner parameter key=value (repeatable)")
		_ = fs.Parse(rest[1:])

		q := gpu.NewQueue(
			func() config.Config { return cfg },
			func() []workflow.Recipe { return nil },
			inboxStore,
			projStore,
			func(snap gpu.QueueSnapshot) {
				if !*asJSON && snap.Running != nil {
					fmt.Fprintf(os.Stderr, "\r[%3d%%] %s   ", snap.Running.Percent, snap.Running.Stage)
				}
			},
		)
		_, doneCh := q.Enqueue(gpu.JobRequest{
			Kind:          "runner",
			RunnerID:      runnerID,
			Title:         runnerID,
			Params:        parseParamFlags(params),
			ProjectSlug:   *projectSlug,
			SourceAssetID: *sourceAsset,
			CreatedBy:     "cli",
		})
		res := <-doneCh
		if !*asJSON {
			fmt.Fprintln(os.Stderr)
		}
		if *asJSON {
			printJSON(res)
		} else if res.Status != "done" {
			fmt.Fprintf(os.Stderr, "Runner failed: %s\n", res.Error)
			os.Exit(1)
		} else {
			fmt.Printf("Done in %.2fs:\n", res.ElapsedSec)
			for _, p := range res.Outputs {
				fmt.Println(" ", p)
			}
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown runner subcommand: %s\n", sub)
		os.Exit(2)
	}
}

func handleVRAM(cfg config.Config, args []string) {
	if len(args) > 0 && strings.ToLower(args[0]) == "release" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("vram release", flag.ExitOnError)
	keep := fs.String("keep", "", "Service key to keep running")
	force := fs.Bool("force", false, "Skip waiting for cross-process GPU lock")
	asJSON := fs.Bool("json", false, "Output JSON")
	_ = fs.Parse(args)

	var st gpu.Status
	var err error
	if *force {
		st, err = gpu.ReleaseVRAM(cfg, *keep)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err = gpu.ReleaseVRAMLocked(ctx, cfg, *keep)
	}
	if err != nil {
		if *asJSON {
			printJSON(map[string]any{"ok": false, "error": err.Error(), "gpu": st})
		} else {
			fmt.Fprintf(os.Stderr, "vram release failed: %v\n", err)
		}
		os.Exit(1)
	}
	if *asJSON {
		printJSON(map[string]any{"ok": true, "gpu": st})
		return
	}
	fmt.Printf("VRAM released: %d / %d MiB used (free %d MiB, %d°C)\n", st.UsedMiB, st.TotalMiB, st.FreeMiB, st.TempC)
}

func handleInspect(cfg config.Config, args []string) {
	fs := flag.NewFlagSet("inspect", flag.ExitOnError)
	offline := fs.Bool("offline", false, "Skip live ComfyUI /object_info probe")
	asJSON := fs.Bool("json", false, "Output JSON")
	// Separate positional file paths from flags so flags can appear before or after paths
	var files []string
	var flagArgs []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
		} else {
			files = append(files, a)
		}
	}
	_ = fs.Parse(flagArgs)
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hopper inspect <file...> [--offline] [--json]")
		os.Exit(2)
	}

	expanded, err := ingest.ExpandAssetPaths(files, 2)
	if err != nil {
		fmt.Fprintf(os.Stderr, "inspect error: %v\n", err)
		os.Exit(1)
	}
	if len(expanded) == 0 {
		fmt.Fprintln(os.Stderr, "未在指定路径中发现可导入的模型、LoRA 或工作流文件")
		os.Exit(1)
	}

	recs, _ := loadAllRecipes(cfg)
	var sharedOI *comfy.ObjectInfo
	if !*offline && strings.TrimSpace(cfg.ComfyURL) != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if fetched, err := comfy.NewClient(cfg.ComfyURL).FetchObjectInfo(ctx); err == nil {
			sharedOI = &fetched
		}
		cancel()
	}

	reports := make([]ingest.InspectReport, 0, len(expanded))
	for _, p := range expanded {
		rep, err := ingest.Inspect(cfg, recs, p, ingest.Options{
			ObjectInfo:     sharedOI,
			SkipComfyProbe: *offline || sharedOI == nil,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "inspect error (%s): %v\n", p, err)
			os.Exit(1)
		}
		reports = append(reports, rep)
	}

	if *asJSON {
		if len(reports) == 1 {
			printJSON(reports[0])
		} else {
			printJSON(map[string]any{"reports": reports, "count": len(reports)})
		}
		return
	}

	for _, r := range reports {
		fmt.Printf("%-36s | %-12s | %-14s | %-10s | %6.1f MB | %dms | %s\n",
			r.Filename, r.Kind, r.Arch, r.Status, r.SizeMB, r.ElapsedMS, r.SuggestedSubdir)
		if r.SuggestedDest != "" {
			fmt.Printf("  dest: %s (conflict=%v)\n", r.SuggestedDest, r.Conflict)
		}
		if r.EscalationReason != "" {
			fmt.Printf("  note: %s\n", r.EscalationReason)
		}
	}
}

func handleImport(cfg config.Config, args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hopper import <file> [--root <dir>] [--subdir <rel>] [--conflict abort|skip|overwrite] [--trash-source] [--strength 0.8] [--triggers a,b] [--summary text] [--id id] [--name name] [--json]")
		os.Exit(2)
	}
	srcPath, flagArgs := splitImportArgs(args)
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	root := fs.String("root", "", "Override target model root")
	subdir := fs.String("subdir", "", "Override target subdirectory (e.g. checkpoints, loras/Krea-2)")
	filename := fs.String("filename", "", "Optional target filename override")
	conflict := fs.String("conflict", "abort", "Conflict policy: abort | skip | overwrite")
	trashSource := fs.Bool("trash-source", false, "Move source file to system Recycle Bin/Trash after verified import (or instant Move on same volume)")
	strength := fs.Float64("strength", 0, "Recommended LoRA strength")
	triggers := fs.String("triggers", "", "Comma-separated LoRA trigger words")
	summary := fs.String("summary", "", "Optional LoRA notes/summary")
	wfID := fs.String("id", "", "Recipe ID when importing a workflow JSON")
	wfName := fs.String("name", "", "Recipe display name when importing a workflow JSON")
	asJSON := fs.Bool("json", false, "Output JSON")
	_ = fs.Parse(flagArgs)

	if srcPath == "" {
		fmt.Fprintln(os.Stderr, "missing source file path")
		os.Exit(2)
	}

	req := ingest.ImportRequest{
		SourcePath:     srcPath,
		TargetRoot:     *root,
		Subdir:         *subdir,
		Filename:       *filename,
		ConflictPolicy: *conflict,
		TrashSource:    *trashSource,
		WorkflowID:     *wfID,
		WorkflowName:   *wfName,
	}
	if *strength > 0 || strings.TrimSpace(*triggers) != "" || strings.TrimSpace(*summary) != "" {
		var trigList []string
		for _, t := range strings.Split(*triggers, ",") {
			if s := strings.TrimSpace(t); s != "" {
				trigList = append(trigList, s)
			}
		}
		req.LoraMeta = &catalog.UserLoraMetaRecord{
			Strength: *strength,
			Triggers: trigList,
			Summary:  strings.TrimSpace(*summary),
		}
	}

	recs, _ := loadAllRecipes(cfg)
	res, err := ingest.Import(cfg, recs, req)
	if *asJSON {
		printJSON(res)
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "import failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(res.Message)
}

var importValueFlags = map[string]bool{
	"root":     true,
	"subdir":   true,
	"filename": true,
	"conflict": true,
	"strength": true,
	"triggers": true,
	"summary":  true,
	"id":       true,
	"name":     true,
}

func splitImportArgs(args []string) (srcPath string, flagArgs []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flagArgs = append(flagArgs, a)
			trimmed := strings.TrimLeft(a, "-")
			if !strings.Contains(trimmed, "=") && importValueFlags[trimmed] && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		if srcPath == "" {
			srcPath = a
		} else {
			flagArgs = append(flagArgs, a)
		}
	}
	return srcPath, flagArgs
}
