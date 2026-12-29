package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// psReport is the JSON shape of `runbook ps --json`.
type psReport struct {
	State         string `json:"state"` // running | stale | none
	PID           int    `json:"pid,omitempty"`
	PIDFile       string `json:"pid_file"`
	LogFile       string `json:"log_file"`
	Port          int    `json:"port"`
	PortState     string `json:"port_state"` // listening | occupied | free
	PortPID       int    `json:"port_pid,omitempty"`
	PortCommand   string `json:"port_command,omitempty"`
	Uptime        string `json:"uptime,omitempty"`
	UptimeSeconds int64  `json:"uptime_seconds,omitempty"`
	Command       string `json:"command,omitempty"`
}

func newPsCmd() *cobra.Command {
	var port int
	var asJSON bool

	c := &cobra.Command{
		Use:     "ps",
		Aliases: []string{"st"},
		Short:   viper.GetString("commands.ps.short"),
		Long:    viper.GetString("commands.ps.long"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cmd.Flags().GetString("cwd")
			if err != nil {
				return err
			}
			root, layout, err := project.FindRoot(dir, config.ResolveLayout)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("port") {
				port = layout.Port
			}
			pidFile, logFile := layout.PidAbs(root), layout.LogAbs(root)

			st, err := proc.Inspect(pidFile)
			if err != nil {
				return err
			}

			rep := psReport{PIDFile: pidFile, LogFile: logFile, Port: port}
			switch {
			case st.PID == 0:
				rep.State = "none"
			case st.Alive:
				rep.State, rep.PID = "running", st.PID
			default:
				rep.State, rep.PID = "stale", st.PID
			}

			switch inUse := proc.PortInUse(port); {
			case inUse && rep.State == "running":
				// A live runbook server usually owns its port, but the probed
				// port may be a different one held by someone else, so ask the
				// owner before claiming it.
				rep.PortState, rep.PortPID = "listening", rep.PID
				if owner, name, ok := proc.PortOwner(port); ok && owner != rep.PID {
					rep.PortState, rep.PortPID, rep.PortCommand = "occupied", owner, name
				}
			case inUse:
				rep.PortState = "occupied"
				if pid, name, ok := proc.PortOwner(port); ok {
					rep.PortPID, rep.PortCommand = pid, name
				}
			default:
				rep.PortState = "free"
			}

			if rep.State == "running" {
				info := proc.Describe(rep.PID)
				if info.OK {
					rep.Command = info.Command
					rep.Uptime = proc.FormatUptime(info.Uptime)
					rep.UptimeSeconds = int64(info.Uptime.Seconds())
				}
				if rep.Uptime == "" && !st.Since.IsZero() {
					up := time.Since(st.Since)
					rep.Uptime = proc.FormatUptime(up)
					rep.UptimeSeconds = int64(up.Seconds())
				}
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(rep)
			}
			fmt.Fprint(cmd.OutOrStdout(), renderPs(root, rep))
			return nil
		},
	}
	c.Flags().IntVarP(&port, "port", "p", 0, viper.GetString("commands.ps.port"))
	c.Flags().BoolVar(&asJSON, "json", false, viper.GetString("commands.ps.json"))
	return c
}

// renderPs formats a report for humans. Paths are shortened relative to root.
func renderPs(root string, r psReport) string {
	var b strings.Builder
	switch r.State {
	case "running":
		up := ""
		if r.Uptime != "" {
			up = ", up " + r.Uptime
		}
		fmt.Fprintf(&b, "pid %d (running%s)\n", r.PID, up)
		if r.Command != "" {
			fmt.Fprintf(&b, "  command  %s\n", r.Command)
		}
	case "stale":
		fmt.Fprintf(&b, "pid %d (stale: process gone, pid file left behind)\n", r.PID)
		fmt.Fprintln(&b, "  hint     runbook down   # removes the leftover pid file")
	default:
		fmt.Fprintf(&b, "no pid file (%s): server not started\n", rel(root, r.PIDFile))
	}

	switch r.PortState {
	case "listening":
		fmt.Fprintf(&b, "  port     %d listening (pid %d)\n", r.Port, r.PortPID)
	case "occupied":
		switch {
		case r.PortCommand != "":
			fmt.Fprintf(&b, "  port     %d occupied by pid %d (%s), not managed by runbook\n", r.Port, r.PortPID, r.PortCommand)
		case r.PortPID > 0:
			fmt.Fprintf(&b, "  port     %d occupied by pid %d, not managed by runbook\n", r.Port, r.PortPID)
		default:
			fmt.Fprintf(&b, "  port     %d occupied by another process\n", r.Port)
		}
	default:
		fmt.Fprintf(&b, "  port     %d free\n", r.Port)
	}

	if r.State != "none" {
		fmt.Fprintf(&b, "  log      %s\n", rel(root, r.LogFile))
	}
	return b.String()
}
