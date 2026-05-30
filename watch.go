package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type fileState map[string]time.Time

type appProcess struct {
	cmd  *exec.Cmd
	done chan error
}

func runWatcher() {
	cwd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	log.Println("Dev watcher enabled. Watching for changes in .go, .html, .js, and .css files.")

	state, err := snapshotFiles(cwd)
	if err != nil {
		log.Fatal(err)
	}

	child, err := startAppProcess(cwd)
	if err != nil {
		log.Fatal(err)
	}
	defer stopAppProcess(child)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		changed, nextState, err := detectChanges(cwd, state)
		if err != nil {
			log.Println("watch error:", err)
			continue
		}

		if !changed {
			continue
		}

		log.Println("Change detected. Restarting server...")
		stopAppProcess(child)

		child, err = startAppProcess(cwd)
		if err != nil {
			log.Println("restart error:", err)
			continue
		}

		state = nextState
	}
}

func startAppProcess(cwd string) (*appProcess, error) {
	binaryPath := devBinaryPath(cwd)
	if err := os.MkdirAll(filepath.Dir(binaryPath), 0o755); err != nil {
		return nil, err
	}

	build := exec.Command("go", "build", "-o", binaryPath, ".")
	build.Dir = cwd
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	build.Stdin = os.Stdin
	if err := build.Run(); err != nil {
		return nil, err
	}

	cmd := exec.Command(binaryPath)
	cmd.Dir = cwd
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	proc := &appProcess{cmd: cmd, done: make(chan error, 1)}
	go func() {
		proc.done <- cmd.Wait()
	}()

	log.Println("Server started on http://localhost:8080")
	return proc, nil
}

func devBinaryPath(cwd string) string {
	name := "goapp-dev-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	return filepath.Join(cwd, "app", ".tmp", name)
}

func stopAppProcess(proc *appProcess) {
	if proc == nil || proc.cmd == nil || proc.cmd.Process == nil {
		return
	}

	_ = proc.cmd.Process.Kill()

	select {
	case err := <-proc.done:
		if err != nil {
			log.Println("server exited:", err)
		}
	case <-time.After(2 * time.Second):
		log.Println("server shutdown timed out")
	}
}

func snapshotFiles(root string) (fileState, error) {
	state := make(fileState)

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}

		if !isWatchedFile(path) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		state[path] = info.ModTime()
		return nil
	})

	return state, err
}

func detectChanges(root string, previous fileState) (bool, fileState, error) {
	next, err := snapshotFiles(root)
	if err != nil {
		return false, nil, err
	}

	if len(next) != len(previous) {
		return true, next, nil
	}

	for path, modTime := range next {
		prevTime, ok := previous[path]
		if !ok || !prevTime.Equal(modTime) {
			return true, next, nil
		}
	}

	return false, next, nil
}

func isWatchedFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go", ".html", ".js", ".css":
		return true
	default:
		return false
	}
}
