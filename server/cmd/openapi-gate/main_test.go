package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestContractPassesAndReportsOperations(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", ".."))
	r, err := checkContract(filepath.Join(root, "contracts", "public-api.openapi.yaml"), root)
	if err != nil {
		t.Fatal(err)
	}
	if r.Paths != 123 || r.Operations != 146 {
		t.Fatalf("contract baseline changed: got %+v, want 123 paths and 146 operations; review the contract and update this assertion deliberately", r)
	}
}

func TestContractRejectsDuplicateOperationID(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", ".."))
	original, err := os.ReadFile(filepath.Join(root, "contracts", "public-api.openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(string(original), "operationId: deleteAccount", "operationId: duplicatedOperation", 1)
	mutated = strings.Replace(mutated, "operationId: createAccountRecoveryCode", "operationId: duplicatedOperation", 1)
	path := filepath.Join(t.TempDir(), "contract.yaml")
	if err := os.WriteFile(path, []byte(mutated), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkContract(path, root); err == nil || !strings.Contains(err.Error(), "duplicate operationId") {
		t.Fatalf("expected duplicate operationId error, got %v", err)
	}
}

func TestContractRejectsDuplicateYAMLKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contract.yaml")
	content := `openapi: 3.1.0
openapi: 3.0.0
paths:
  /health:
    get:
      operationId: getHealth
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkContract(path, t.TempDir()); err == nil || !strings.Contains(err.Error(), "duplicate YAML key") {
		t.Fatalf("expected duplicate YAML key error, got %v", err)
	}
}

func TestSourceAnnotationCannotEscapeRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside-source.go")
	if err := os.WriteFile(outside, []byte("package outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(outside) })
	operation := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "x-source-file"},
		{Kind: yaml.ScalarNode, Value: "../outside-source.go"},
	}}
	if err := validateSourceFile(operation, root, "GET /health"); err == nil || !strings.Contains(err.Error(), "outside source root") {
		t.Fatalf("expected source-root escape error, got %v", err)
	}
}
