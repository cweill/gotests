// A commandline tool for generating table-driven Go tests.
//
// This tool can generate tests for specific Go source files or an entire
// directory. By default, it prints its output to stdout.
//
// Usage:
//
//	$ gotests [options] PATH ...
//
// Available options:
//
//		-all                  generate tests for all functions and methods
//
//		-excl                 regexp. generate tests for functions and methods that don't
//		                      match. Takes precedence over -only, -exported, and -all
//
//		-exported             generate tests for exported functions and methods. Takes
//		                      precedence over -only and -all
//
//		-i                    print test inputs in error messages
//
//		-named                switch table tests from using slice to map (with test name for the key)
//
//		-only                 regexp. generate tests for functions and methods that match only.
//		                      Takes precedence over -all
//
//	  -package_test         generate black-box tests in the external <pkg>_test package.
//	                        Implies -exported
//
//	  -nosubtests           disable generating tests using the Go 1.7 subtests feature
//
//		-parallel             enable generating parallel subtests using the Go 1.7 feature
//
//		-w                    write output to (test) files instead of stdout
//
//		-template_dir         Path to a directory containing custom test code templates. Takes
//		                      precedence over -template. This can also be set via environment
//		                      variable GOTESTS_TEMPLATE_DIR
//
//		-template             Specify custom test code templates, e.g. testify. This can also
//		                      be set via environment variable GOTESTS_TEMPLATE
//
//		-template_params_file read external parameters to template by json with file
//
//		-template_params      read external parameters to template by json with stdin
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/cweill/gotests/gotests/process"
	"github.com/cweill/gotests/internal/ai"
)

var (
	onlyFuncs          = flag.String("only", "", `regexp. generate tests for functions and methods that match only. Takes precedence over -all`)
	exclFuncs          = flag.String("excl", "", `regexp. generate tests for functions and methods that don't match. Takes precedence over -only, -exported, and -all`)
	exportedFuncs      = flag.Bool("exported", false, `generate tests for exported functions and methods. Takes precedence over -only and -all`)
	allFuncs           = flag.Bool("all", false, "generate tests for all functions and methods")
	packageTest        = flag.Bool("package_test", false, "generate black-box tests in the external <pkg>_test package. Implies -exported")
	printInputs        = flag.Bool("i", false, "print test inputs in error messages")
	writeOutput        = flag.Bool("w", false, "write output to (test) files instead of stdout")
	templateDir        = flag.String("template_dir", "", `optional. Path to a directory containing custom test code templates. Takes precedence over -template. This can also be set via environment variable GOTESTS_TEMPLATE_DIR`)
	template           = flag.String("template", "", `optional. Specify custom test code templates, e.g. testify. This can also be set via environment variable GOTESTS_TEMPLATE`)
	templateParamsPath = flag.String("template_params_file", "", "read external parameters to template by json with file")
	templateParams     = flag.String("template_params", "", "read external parameters to template by json with stdin")
	useGoCmp           = flag.Bool("use_go_cmp", false, "use cmp.Equal (google/go-cmp) instead of reflect.DeepEqual")
	useAI              = flag.Bool("ai", false, "generate test cases using AI (requires Ollama or a LiteLLM proxy)")
	aiProvider         = flag.String("ai-provider", "ollama", `AI provider: "ollama" or "litellm" (a LiteLLM proxy; API key from LITELLM_API_KEY)`)
	aiModel            = flag.String("ai-model", "qwen2.5-coder:0.5b", "AI model to use for test generation (with -ai-provider litellm: a model name served by the proxy)")
	aiEndpoint         = flag.String("ai-endpoint", "http://localhost:11434", "AI API endpoint (with -ai-provider litellm the default is "+ai.DefaultLiteLLMEndpoint+")")
	aiMinCases         = flag.Int("ai-min-cases", 3, "minimum number of test cases to generate with AI")
	aiMaxCases         = flag.Int("ai-max-cases", 10, "maximum number of test cases to generate with AI")
	version            = flag.Bool("version", false, "print version information and exit")
)

var (
	// nosubtests is always set to default value of true when Go < 1.7.
	// When >= Go 1.7 the default value is changed to false by the
	// flag.BoolVar but can be overridden by setting nosubtests to true
	nosubtests = true

	// parallel is default false.
	parallel bool

	// use map instead of slice for table tests.
	named bool
)

func main() {
	flag.Parse()
	args := flag.Args()

	if *version {
		printVersion()
		return
	}

	// Validate AI parameters and warn user
	var aiAPIKey string
	if *useAI {
		model, endpoint, err := resolveAIFlags(*aiProvider, *aiModel, *aiEndpoint, setFlags())
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		*aiModel, *aiEndpoint = model, endpoint
		if *aiProvider == "litellm" {
			aiAPIKey = os.Getenv("LITELLM_API_KEY")
		}

		// Warn about sending code to AI provider
		fmt.Fprintf(os.Stderr, "⚠️  WARNING: Function source code will be sent to AI provider at %s\n", *aiEndpoint)
		fmt.Fprintf(os.Stderr, "   Ensure your code does not contain secrets or sensitive information.\n\n")

		// Validate parameters
		if *aiMinCases < 1 {
			fmt.Fprintf(os.Stderr, "Error: -ai-min-cases must be at least 1, got %d\n", *aiMinCases)
			os.Exit(1)
		}
		if *aiMaxCases > 100 {
			fmt.Fprintf(os.Stderr, "Error: -ai-max-cases must be at most 100, got %d\n", *aiMaxCases)
			os.Exit(1)
		}
		if *aiMinCases > *aiMaxCases {
			fmt.Fprintf(os.Stderr, "Error: -ai-min-cases (%d) cannot be greater than -ai-max-cases (%d)\n", *aiMinCases, *aiMaxCases)
			os.Exit(1)
		}
	}

	process.Run(os.Stdout, args, &process.Options{
		OnlyFuncs:          *onlyFuncs,
		ExclFuncs:          *exclFuncs,
		ExportedFuncs:      *exportedFuncs,
		AllFuncs:           *allFuncs,
		PackageTest:        *packageTest,
		PrintInputs:        *printInputs,
		Subtests:           !nosubtests,
		Parallel:           parallel,
		Named:              named,
		WriteOutput:        *writeOutput,
		Template:           valOrGetenv(*template, "GOTESTS_TEMPLATE"),
		TemplateDir:        valOrGetenv(*templateDir, "GOTESTS_TEMPLATE_DIR"),
		TemplateParamsPath: *templateParamsPath,
		TemplateParams:     *templateParams,
		UseGoCmp:           *useGoCmp,
		UseAI:              *useAI,
		AIProvider:         *aiProvider,
		AIModel:            *aiModel,
		AIEndpoint:         *aiEndpoint,
		AIAPIKey:           aiAPIKey,
		AIMinCases:         *aiMinCases,
		AIMaxCases:         *aiMaxCases,
	})
}

func printVersion() {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		fmt.Println("gotests (unknown version)")
		return
	}

	version := info.Main.Version
	if version == "" || version == "(devel)" {
		version = "development"
	}

	fmt.Printf("gotests %s\n", version)
	fmt.Printf("Go version: %s\n", info.GoVersion)

	// Print VCS information if available
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			fmt.Printf("Git commit: %s\n", setting.Value)
		}
		if setting.Key == "vcs.time" {
			fmt.Printf("Build time: %s\n", setting.Value)
		}
	}
}

func valOrGetenv(val, key string) string {
	if val != "" {
		return val
	}
	return os.Getenv(key)
}

// setFlags returns the names of the flags given on the command line.
func setFlags() map[string]bool {
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	return set
}

// resolveAIFlags applies provider-specific defaults: the -ai-model and
// -ai-endpoint defaults are Ollama's, so with -ai-provider litellm an unset
// endpoint becomes the proxy's default and an unset model is left empty (the
// provider then lists the models the proxy serves).
func resolveAIFlags(provider, model, endpoint string, set map[string]bool) (string, string, error) {
	switch provider {
	case "ollama":
		if model == "" {
			return "", "", fmt.Errorf("-ai-model cannot be empty when using -ai flag")
		}
		return model, endpoint, nil
	case "litellm":
		if !set["ai-model"] {
			model = ""
		}
		if !set["ai-endpoint"] {
			endpoint = ai.DefaultLiteLLMEndpoint
		}
		return model, endpoint, nil
	default:
		return "", "", fmt.Errorf(`-ai-provider must be "ollama" or "litellm", got %q`, provider)
	}
}
