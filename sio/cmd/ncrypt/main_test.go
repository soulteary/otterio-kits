package main

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldArgs, oldFlags, oldChan, oldClean := os.Args, flag.CommandLine, cleanChan, cleanFn
	oldStdout, oldStderr := os.Stdout, os.Stderr
	oldList, oldDecrypt, oldCipher, oldPassword := listFlag, decryptFlag, cipherFlag, passwordFlag
	defer func() {
		os.Args, flag.CommandLine, cleanChan, cleanFn = oldArgs, oldFlags, oldChan, oldClean
		os.Stdout, os.Stderr = oldStdout, oldStderr
		listFlag, decryptFlag, cipherFlag, passwordFlag = oldList, oldDecrypt, oldCipher, oldPassword
	}()

	report := make(chan int, 1)
	cleanChan, cleanFn = report, nil
	os.Args = append([]string{"ncrypt"}, args...)
	flag.CommandLine = flag.NewFlagSet("ncrypt", flag.ContinueOnError)
	for _, name := range []string{"list", "d", "cipher", "p"} {
		f := oldFlags.Lookup(name)
		if err := f.Value.Set(f.DefValue); err != nil {
			t.Fatalf("resetting %s: %v", f.Name, err)
		}
		flag.Var(f.Value, f.Name, f.Usage)
	}

	output := func(name string) *os.File {
		t.Helper()
		file, err := os.Create(filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	os.Stdout, os.Stderr = output("stdout"), output("stderr")
	done := make(chan struct{})
	go func() {
		defer close(done)
		main()
	}()
	<-done
	code := codeOK
	select {
	case code = <-report:
	default:
	}
	for _, cleanup := range cleanFn {
		cleanup(code)
	}
	content := func(file *os.File) string {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	return code, content(os.Stdout), content(os.Stderr)
}

func TestCommandRoundTripAcrossFileAndStandardOutput(t *testing.T) {
	dir := t.TempDir()
	input, ciphertext := filepath.Join(dir, "message"), filepath.Join(dir, "ciphertext")
	plaintext := []byte("first line\nsecond line\n")
	if err := os.WriteFile(input, plaintext, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := runCommand(t, "-cipher", "C20P1305", "-p", "test password", input, ciphertext); code != codeOK || stdout != "" || stderr != "" {
		t.Fatalf("encrypt (%d) stdout=%q stderr=%q", code, stdout, stderr)
	}
	encrypted, err := os.ReadFile(ciphertext)
	if err != nil || len(encrypted) <= len(plaintext)+32 || bytes.Contains(encrypted, plaintext) {
		t.Fatalf("unexpected ciphertext length %d, read error %v", len(encrypted), err)
	}
	if code, stdout, stderr := runCommand(t, "-d", "-p", "test password", ciphertext); code != codeOK || stdout != string(plaintext) || stderr != "" {
		t.Fatalf("decrypt (%d) stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestCommandUsageAndInputErrors(t *testing.T) {
	t.Run("supported ciphers", func(t *testing.T) {
		code, stdout, stderr := runCommand(t, "-list")
		aes, chacha := strings.Index(stdout, "AES256"), strings.Index(stdout, "C20P1305")
		if code != codeOK || stderr != "" || aes < 0 || chacha <= aes {
			t.Fatalf("list (%d) stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
	for _, tc := range []struct {
		name, message string
		args          []string
	}{
		{"unknown cipher", "Unknown cipher: other", []string{"-cipher", "other"}},
		{"too many paths", "Unknown arguments:", []string{"one", "two", "three"}},
		{"missing input", "Failed to open", []string{"-p", "test password", filepath.Join(t.TempDir(), "missing")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCommand(t, tc.args...)
			if code != codeError || stdout != "" || !strings.Contains(stderr, tc.message) {
				t.Fatalf("command (%d) stdout=%q stderr=%q; want error %q", code, stdout, stderr, tc.message)
			}
		})
	}
	t.Run("truncated header removes partial output", func(t *testing.T) {
		dir := t.TempDir()
		input, output := filepath.Join(dir, "truncated"), filepath.Join(dir, "plaintext")
		if err := os.WriteFile(input, []byte("short"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runCommand(t, "-d", "-p", "test password", input, output)
		if code != codeError || stdout != "" || !strings.Contains(stderr, "Failed to read salt") {
			t.Fatalf("truncated input (%d), stdout=%q stderr=%q", code, stdout, stderr)
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatalf("partial output remains: stat error = %v", err)
		}
	})
}
