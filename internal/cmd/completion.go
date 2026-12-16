package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	output "github.com/openstatusHQ/cli/internal/cli"
)

const internalCompletionCmdName = "__completion"

func completionCmd() *cli.Command {
	return &cli.Command{
		Name:      "completion",
		Usage:     "Generate shell completion script",
		UsageText: "openstatus completion <bash|zsh|fish|powershell>",
		Description: `Output a shell completion script for bash, zsh, fish, or powershell.

Setup:

  # Bash (~/.bashrc)
  source <(openstatus completion bash)

  # Zsh (~/.zshrc)
  source <(openstatus completion zsh)

  # Fish
  openstatus completion fish > ~/.config/fish/completions/openstatus.fish

  # PowerShell ($PROFILE)
  openstatus completion powershell | Out-String | Invoke-Expression`,
		ShellComplete: func(ctx context.Context, cmd *cli.Command) {
			for _, sh := range []string{"bash", "zsh", "fish", "powershell"} {
				fmt.Fprintln(cmd.Root().Writer, sh)
			}
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() == 0 {
				return cli.ShowSubcommandHelp(cmd)
			}
			shell := strings.ToLower(strings.TrimSpace(cmd.Args().First()))
			target := shell
			switch shell {
			case "bash", "zsh", "fish", "pwsh":
			case "powershell":
				target = "pwsh"
			default:
				return output.UsageErrorf("unsupported shell %q: must be bash, zsh, fish, or powershell", shell)
			}
			comp := cmd.Root().Command(internalCompletionCmdName)
			if comp == nil {
				return fmt.Errorf("shell completion is not enabled")
			}
			var buf bytes.Buffer
			comp.Writer = &buf
			comp.ErrWriter = cmd.Root().ErrWriter
			if err := comp.Run(ctx, []string{internalCompletionCmdName, target}); err != nil {
				return err
			}
			script := buf.String()
			if target == "pwsh" {
				// Replace file-name lookup ($MyInvocation.MyCommand.Name) so
				// `openstatus completion powershell | Out-String | Invoke-Expression` works.
				rootName := cmd.Root().Name
				script = strings.ReplaceAll(script, "$fn = $($MyInvocation.MyCommand.Name)\n$name = $fn -replace \"(.*)\\.ps1$\", '$1'\n", "")
				script = strings.ReplaceAll(script, "-CommandName $name", fmt.Sprintf("-CommandName '%s'", rootName))
			}
			_, err := fmt.Fprint(cmd.Root().Writer, script)
			return err
		},
	}
}

// enumFlagValues maps command-qualified or general enum flags to valid values
// for shell tab-completion.
var globalEnumFlagValues = map[string][]string{
	"severity":   {"critical", "major", "minor"},
	"time-range": {"1d", "7d", "14d"},
	"method":     {"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
	"sort":       {"arrival", "latency", "region", "status"},
}

func enumValuesForCommand(cmd *cli.Command, flag string) []string {
	if !cmdHasFlag(cmd, flag) {
		return nil
	}
	if vals, ok := globalEnumFlagValues[flag]; ok {
		return vals
	}
	full := cmd.FullName()
	switch flag {
	case "kind":
		if strings.Contains(full, "monitors pings") {
			return []string{"success", "fail"}
		}
		if strings.Contains(full, "monitors list") {
			return []string{"http", "tcp", "dns", "icmp", "grpc", "heartbeat"}
		}
	case "status":
		if strings.Contains(full, "status-report") {
			return []string{"investigating", "identified", "monitoring", "resolved"}
		}
		if strings.Contains(full, "incident") {
			return []string{"open", "mitigated", "resolved", "canceled"}
		}
	}
	return nil
}

func cmdHasFlag(cmd *cli.Command, name string) bool {
	if cmd == nil || name == "" {
		return false
	}
	for _, f := range cmd.Flags {
		if slices.Contains(f.Names(), name) {
			return true
		}
	}
	return false
}

func parseEnumCompletionFlag(tok string) (flagName string, ok bool) {
	if tok == "-X" {
		return "method", true
	}
	if strings.HasPrefix(tok, "--") && !strings.Contains(tok, "=") && len(tok) > 2 {
		return strings.TrimPrefix(tok, "--"), true
	}
	return "", false
}

// completeEnumValues returns enum suggestions when args is awaiting a value for
// a supported enum flag (either bash/zsh `[... --flag]` or fish `[... --flag prefix]`).
func completeEnumValues(cmd *cli.Command, args []string) ([]string, bool) {
	cleaned := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--generate-shell-completion" {
			continue
		}
		cleaned = append(cleaned, a)
	}
	if len(cleaned) == 0 {
		return nil, false
	}

	var flagTok, prefix string
	last := cleaned[len(cleaned)-1]
	if name, ok := parseEnumCompletionFlag(last); ok {
		flagTok = name
	} else if len(cleaned) >= 2 && !strings.HasPrefix(last, "-") {
		if name, ok := parseEnumCompletionFlag(cleaned[len(cleaned)-2]); ok {
			flagTok = name
			prefix = last
		}
	}
	if flagTok == "" {
		return nil, false
	}

	vals := enumValuesForCommand(cmd, flagTok)
	if len(vals) == 0 {
		return nil, false
	}
	if prefix == "" {
		return vals, true
	}
	var out []string
	for _, v := range vals {
		if strings.HasPrefix(v, prefix) {
			out = append(out, v)
		}
	}
	return out, true
}

func attachEnumCompletions(cmds []*cli.Command) {
	for _, c := range cmds {
		attachEnumCompletions(c.Commands)
		if c.ShellComplete != nil {
			continue
		}
		c.ShellComplete = func(ctx context.Context, cmd *cli.Command) {
			if vals, ok := completeEnumValues(cmd, os.Args[1:]); ok {
				w := cmd.Root().Writer
				for _, v := range vals {
					fmt.Fprintln(w, v)
				}
				return
			}
			cli.DefaultCompleteWithFlags(ctx, cmd)
		}
	}
}
