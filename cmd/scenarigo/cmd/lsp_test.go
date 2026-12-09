package cmd

import (
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// useStdin feeds input to os.Stdin through a pipe. The write end stays open
// when keepOpen is set, so that the server blocks on reading.
func useStdin(t *testing.T, input string, keepOpen bool) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		w.Close()
		r.Close()
	})
	go func() {
		_, _ = io.WriteString(w, input)
		if !keepOpen {
			w.Close()
		}
	}()
}

func TestLSP(t *testing.T) {
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	origStdout := os.Stdout
	os.Stdout = devnull
	t.Cleanup(func() {
		os.Stdout = origStdout
		devnull.Close()
	})

	t.Run("closed input", func(t *testing.T) {
		useStdin(t, "", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		if err := lspCmd.RunE(cmd, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("invalid header", func(t *testing.T) {
		useStdin(t, "bogus\r\n\r\n", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		err := lspCmd.RunE(cmd, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid header line") {
			t.Fatalf("expected an invalid header error, got %v", err)
		}
	})
	t.Run("profiles", func(t *testing.T) {
		dir := t.TempDir()
		setProfiles(t, filepath.Join(dir, "cpu.pprof"), filepath.Join(dir, "mem.pprof"))
		useStdin(t, "", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		if err := lspCmd.RunE(cmd, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, name := range []string{"cpu.pprof", "mem.pprof"} {
			assertProfile(t, filepath.Join(dir, name))
		}
	})
	t.Run("profile in a missing directory", func(t *testing.T) {
		setProfiles(t, filepath.Join(t.TempDir(), "missing", "cpu.pprof"), "")
		useStdin(t, "", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		err := lspCmd.RunE(cmd, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to create the CPU profile") {
			t.Fatalf("expected a CPU profile error, got %v", err)
		}
	})
	t.Run("heap profile in a missing directory", func(t *testing.T) {
		setProfiles(t, "", filepath.Join(t.TempDir(), "missing", "mem.pprof"))
		useStdin(t, "", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		err := lspCmd.RunE(cmd, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to create the heap profile") {
			t.Fatalf("expected a heap profile error before the server runs, got %v", err)
		}
	})
	t.Run("one file for both profiles", func(t *testing.T) {
		dir := t.TempDir()
		setProfiles(t, filepath.Join(dir, "prof"), filepath.Join(dir, "x")+"/../prof")
		useStdin(t, "", false)
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		err := lspCmd.RunE(cmd, nil)
		if err == nil || !strings.Contains(err.Error(), "name the same file") {
			t.Fatalf("expected a same file error, got %v", err)
		}
	})
	t.Run("canceled context", func(t *testing.T) {
		useStdin(t, "", true)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cmd := &cobra.Command{}
		cmd.SetContext(ctx)
		if err := lspCmd.RunE(cmd, nil); err != nil {
			t.Fatalf("cancellation must not be reported: %v", err)
		}
	})
}

func setProfiles(t *testing.T, cpu, mem string) {
	t.Helper()
	lspCPUProfile, lspMemProfile = cpu, mem
	t.Cleanup(func() { lspCPUProfile, lspMemProfile = "", "" })
}

// assertProfile checks that a profile was written: pprof writes gzipped
// protocol buffers.
func assertProfile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if len(data) == 0 {
		t.Fatalf("%s: empty profile", path)
	}
}
