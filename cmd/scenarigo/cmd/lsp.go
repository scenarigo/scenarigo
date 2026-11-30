package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync"

	"github.com/scenarigo/scenarigo/internal/lsp"
	"github.com/spf13/cobra"
)

var (
	lspCPUProfile string
	lspMemProfile string
)

func init() {
	lspCmd.Flags().StringVar(&lspCPUProfile, "cpuprofile", "", "write a CPU profile to the file while the server runs")
	lspCmd.Flags().StringVar(&lspMemProfile, "memprofile", "", "write a heap profile to the file when the server stops")
	rootCmd.AddCommand(lspCmd)
}

var lspCmd = &cobra.Command{
	Use:   "lsp",
	Short: "start the LSP server",
	Long: `Start the Language Server Protocol server for scenarigo YAML files (config and test scenarios).

The server talks to the editor over stdin and stdout. It reads scenarigo.yaml
from the workspace root sent by the editor; the --config and --root flags are
ignored.

The profiles of --cpuprofile and --memprofile are written when the server
stops on an exit notification, on the end of its input, or on an interrupt.
A process killed by another signal writes no complete profile.`,
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, args []string) error {
		stopProfiles, err := startProfiles(lspCPUProfile, lspMemProfile)
		if err != nil {
			return err
		}
		var once sync.Once
		var stopErr error
		stop := func() {
			once.Do(func() { stopErr = stopProfiles() })
		}
		server := lsp.NewServer(lsp.WithBeforeExit(func() {
			stop()
			if stopErr != nil {
				fmt.Fprintln(os.Stderr, stopErr)
			}
		}))
		err = server.Run(cmd.Context())
		stop()
		if errors.Is(err, context.Canceled) {
			err = nil
		}
		return errors.Join(err, stopErr)
	},
}

// startProfiles creates the profile files that are set, so that a wrong path
// shows when the server starts, and starts the CPU profile. It returns a
// function that stops the CPU profile and writes the heap profile.
func startProfiles(cpuPath, memPath string) (func() error, error) {
	if cpuPath != "" && filepath.Clean(cpuPath) == filepath.Clean(memPath) {
		return nil, errors.New("--cpuprofile and --memprofile name the same file")
	}
	var cpu, mem *os.File
	if cpuPath != "" {
		f, err := os.Create(cpuPath)
		if err != nil {
			return nil, fmt.Errorf("failed to create the CPU profile: %w", err)
		}
		cpu = f
	}
	if memPath != "" {
		f, err := os.Create(memPath)
		if err != nil {
			if cpu != nil {
				cpu.Close()
			}
			return nil, fmt.Errorf("failed to create the heap profile: %w", err)
		}
		mem = f
	}
	if cpu != nil {
		if err := pprof.StartCPUProfile(cpu); err != nil {
			cpu.Close()
			if mem != nil {
				mem.Close()
			}
			return nil, fmt.Errorf("failed to start the CPU profile: %w", err)
		}
	}
	return func() error {
		var errs []error
		if cpu != nil {
			pprof.StopCPUProfile()
			if err := cpu.Close(); err != nil {
				errs = append(errs, fmt.Errorf("failed to write the CPU profile: %w", err))
			}
		}
		if mem != nil {
			if err := writeHeapProfile(mem); err != nil {
				errs = append(errs, fmt.Errorf("failed to write the heap profile: %w", err))
			}
		}
		return errors.Join(errs...)
	}, nil
}

func writeHeapProfile(f *os.File) error {
	runtime.GC() // the in-use samples are those of the last GC
	if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
