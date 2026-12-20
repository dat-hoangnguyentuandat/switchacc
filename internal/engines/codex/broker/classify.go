package broker

import "strings"

// InvocationMode determines whether codex-broker runs in direct passthrough or multiplexed mode.
type InvocationMode int

const (
	ModePassthrough InvocationMode = iota
	ModeMultiplex
)

var passthroughFlags = map[string]bool{
	"--startup-oauth":        true,
	"--print-startup-config": true,
	"--startup-sign-out":     true,
	"--help":                 true,
	"-h":                     true,
	"--version":              true,
	"-V":                     true,
}

var flagsTakingValue = map[string]bool{
	"-c":                 true,
	"--config":           true,
	"--cd":               true,
	"-C":                 true,
	"--enable":           true,
	"--disable":          true,
	"-m":                 true,
	"--model":            true,
	"-p":                 true,
	"--profile":          true,
	"-s":                 true,
	"--sandbox":          true,
	"-a":                 true,
	"--ask-for-approval": true,
}

var appServerPassthroughSubcommands = map[string]bool{
	"daemon":               true,
	"proxy":                true,
	"generate-ts":          true,
	"generate-json-schema": true,
}

// HasBrokerRuntimeEnv reports whether env contains any non-empty TCS_CODEX_* variable.
func HasBrokerRuntimeEnv(env []string) bool {
	for _, entry := range env {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			continue
		}
		key := strings.ToUpper(entry[:idx])
		val := strings.TrimSpace(entry[idx+1:])
		if val == "" {
			continue
		}
		if strings.HasPrefix(key, "TCS_CODEX_") {
			return true
		}
	}
	return false
}

// ClassifyInvocation decides whether args+env represent a multiplexed app-server launch or passthrough.
func ClassifyInvocation(args []string, env []string) InvocationMode {
	for _, raw := range args {
		arg := strings.TrimSpace(raw)
		if passthroughFlags[arg] {
			return ModePassthrough
		}
		if eq := strings.IndexByte(arg, '='); eq > 0 {
			if passthroughFlags[arg[:eq]] {
				return ModePassthrough
			}
		}
	}

	subIdx := -1
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				subIdx = i + 1
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && flagsTakingValue[arg] {
				i++
			}
			continue
		}
		subIdx = i
		break
	}

	if subIdx < 0 || args[subIdx] != "app-server" {
		return ModePassthrough
	}
	if subIdx+1 < len(args) {
		next := args[subIdx+1]
		if !strings.HasPrefix(next, "-") && appServerPassthroughSubcommands[next] {
			return ModePassthrough
		}
	}

	if strings.TrimSpace(lookupEnvSlice(env, EnvBrokerAddr)) == "" {
		return ModePassthrough
	}
	if strings.TrimSpace(lookupEnvSlice(env, EnvBrokerToken)) == "" {
		return ModePassthrough
	}
	return ModeMultiplex
}

func lookupEnvSlice(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		entry := env[i]
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			continue
		}
		if strings.EqualFold(entry[:idx], key) {
			return entry[idx+1:]
		}
	}
	return ""
}
