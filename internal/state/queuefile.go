package state

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var fileLocks sync.Map

func ReadAndTruncateLines(path string) ([]string, error) {
	lock := fileLock(path)
	lock.Lock()
	defer lock.Unlock()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return nil, err
	}

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func fileLock(path string) *sync.Mutex {
	abs := path
	if resolved, err := filepath.Abs(path); err == nil {
		abs = resolved
	}
	lock, _ := fileLocks.LoadOrStore(abs, &sync.Mutex{})
	return lock.(*sync.Mutex)
}
