package main

import (
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
)

// Loading the contract for the Network tab's contract column. It is kept out of the net_ files, which may not read files (the audit in
// net_audit_test.go): this reads the workspace's probe.yaml and the OpenAPI documents it names, and gives the net_ code the parsed
// contract only.

// contractCache keeps the parsed contract until a file of it changes, because the Network tab asks for the list every second during a run.
var contractCache struct {
	sync.Mutex
	key  string
	spec *contract.Spec
	bad  bool
}

// netContract returns the workspace's contract. on is false when the workspace names none (no column); a contract that is named but
// cannot be read or has no operations returns on with a nil spec, and every row then says it was not checked.
func (a *App) netContract() (spec *contract.Spec, on bool) {
	cfg, err := a.workspaceConfig()
	if err != nil || cfg == nil {
		return nil, false
	}
	files := cfg.ContractPaths()
	if len(files) == 0 {
		return nil, false
	}
	var key strings.Builder
	for _, f := range files {
		key.WriteString(f)
		if fi, err := os.Stat(f); err == nil {
			key.WriteString("|" + fi.ModTime().String() + "|" + strconv.FormatInt(fi.Size(), 10))
		}
		key.WriteString("\n")
	}
	contractCache.Lock()
	defer contractCache.Unlock()
	if contractCache.key == key.String() {
		return contractCache.spec, true
	}
	s, err := contract.Load(files)
	if err != nil || s == nil || s.Empty() {
		s = nil
	}
	contractCache.key, contractCache.spec = key.String(), s
	return s, true
}
