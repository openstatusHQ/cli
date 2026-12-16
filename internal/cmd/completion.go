package cmd

import (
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
			comp.Writer = cmd.Root().Writer
			comp.ErrWriter = cmd.Root().ErrWriter
			return comp.Run(context.Background(), []string{internalCompletionCmdName, target})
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

func lastNonCompletionArg(args []string) string {
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--generate-shell-completion" {
			continue
		}
		filtered = append(filtered, a)
	}
	if len(filtered) == 0 {
		return ""
	}
	return filtered[len(filtered)-1]
}

func attachEnumCompletions(cmds []*cli.Command) {
	for _, c := range cmds {
		attachEnumCompletions(c.Commands)
		if c.ShellComplete != nil {
			continue
		}
		c.ShellComplete = func(ctx context.Context, cmd *cli.Command) {
			prev := lastNonCompletionArg(os.Args[1:])
			if strings.HasPrefix(prev, "--") && !strings.Contains(prev, "=") {
				name := strings.TrimPrefix(prev, "--")
				if vals := enumValuesForCommand(cmd, name); len(vals) > 0 {
					w := cmd.Root().Writer
					for _, v := range vals {
						fmt.Fprintln(w, v)
					}
					return
				}
			}
			// Check short flags for method (-X)
			if prev == "-X" {
				w := cmd.Root().Writer
				for _, v := range globalEnumFlagValues["method"] {
					fmt.Fprintln(w, v)
				}
				return
			}
			// Avoid printing hidden internal completion command in suggestions
			if slices.Contains(cmd.Names(), cmd.Root().Name) {
				cli.DefaultCompleteWithFlags(ctx, cmd)
				return
			}
			cli.DefaultCompleteWithFlags(ctx, cmd)
		}
	}
}
