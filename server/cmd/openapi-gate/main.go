package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var pathParameterPattern = regexp.MustCompile(`\{([^{}]+)\}`)

var operationMethods = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true,
	"options": true, "head": true, "patch": true, "trace": true,
}

type report struct {
	Paths      int
	Operations int
}

var allowedTransports = map[string]bool{
	"Go": true, "BFF": true, "independent gateway": true,
}

func main() {
	contract := flag.String("contract", "contracts/public-api.openapi.yaml", "OpenAPI contract path")
	sourceRoot := flag.String("source", ".", "repository root used by x-source-file")
	flag.Parse()

	r, err := checkContract(*contract, *sourceRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi gate failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("openapi structure/source gate passed: %d paths, %d operations; runtime route coverage and semantic compatibility are not checked\n", r.Paths, r.Operations)
}

func checkContract(contractPath, sourceRoot string) (report, error) {
	data, err := os.ReadFile(contractPath)
	if err != nil {
		return report{}, fmt.Errorf("read contract: %w", err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return report{}, fmt.Errorf("parse YAML: %w", err)
	}
	if len(root.Content) != 1 {
		return report{}, errors.New("contract must contain one YAML document")
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return report{}, errors.New("contract root must be a mapping")
	}
	if err := validateUniqueMappingKeys(doc); err != nil {
		return report{}, err
	}
	version, ok := scalarValue(mapValue(doc, "openapi"))
	if !ok || !strings.HasPrefix(version, "3.") {
		return report{}, fmt.Errorf("unsupported or missing openapi version %q", version)
	}
	paths := mapValue(doc, "paths")
	if paths == nil || paths.Kind != yaml.MappingNode {
		return report{}, errors.New("paths must be a mapping")
	}
	if err := validateRefs(doc); err != nil {
		return report{}, err
	}

	seenOperationIDs := map[string]string{}
	result := report{}
	for i := 0; i < len(paths.Content); i += 2 {
		path := paths.Content[i].Value
		item := paths.Content[i+1]
		if strings.HasPrefix(path, "x-") || item.Kind != yaml.MappingNode {
			continue
		}
		result.Paths++
		for j := 0; j < len(item.Content); j += 2 {
			method := strings.ToLower(item.Content[j].Value)
			operation := item.Content[j+1]
			if !operationMethods[method] {
				continue
			}
			if operation.Kind != yaml.MappingNode {
				return report{}, fmt.Errorf("%s %s must be a mapping", strings.ToUpper(method), path)
			}
			result.Operations++
			operationID, ok := scalarValue(mapValue(operation, "operationId"))
			if !ok || strings.TrimSpace(operationID) == "" {
				return report{}, fmt.Errorf("%s %s is missing operationId", strings.ToUpper(method), path)
			}
			if previous, exists := seenOperationIDs[operationID]; exists {
				return report{}, fmt.Errorf("duplicate operationId %q at %s %s (already at %s)", operationID, strings.ToUpper(method), path, previous)
			}
			seenOperationIDs[operationID] = strings.ToUpper(method) + " " + path
			transport, ok := scalarValue(mapValue(operation, "x-transport"))
			if !ok || !allowedTransports[transport] {
				return report{}, fmt.Errorf("%s %s has missing or unsupported x-transport %q", strings.ToUpper(method), path, transport)
			}
			if err := validateSourceFile(operation, sourceRoot, strings.ToUpper(method)+" "+path); err != nil {
				return report{}, err
			}
			if err := validatePathParameters(doc, item, operation, path, strings.ToUpper(method)); err != nil {
				return report{}, err
			}
		}
	}
	if result.Paths == 0 || result.Operations == 0 {
		return report{}, errors.New("contract has no operations")
	}
	return result, nil
}

func validateSourceFile(operation *yaml.Node, sourceRoot, operationName string) error {
	source, ok := scalarValue(mapValue(operation, "x-source-file"))
	if !ok || strings.TrimSpace(source) == "" {
		return fmt.Errorf("%s is missing x-source-file", operationName)
	}
	// Source annotations may include a one-based line suffix.
	if index := strings.LastIndex(source, ":"); index > 0 && isDigits(source[index+1:]) {
		source = source[:index]
	}
	source = filepath.FromSlash(source)
	if filepath.IsAbs(source) {
		return fmt.Errorf("%s has absolute x-source-file %q", operationName, source)
	}
	root, err := filepath.Abs(sourceRoot)
	if err != nil {
		return fmt.Errorf("resolve source root: %w", err)
	}
	resolved := filepath.Clean(filepath.Join(root, source))
	relative, err := filepath.Rel(root, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s has x-source-file outside source root %q", operationName, source)
	}
	if _, err := os.Stat(resolved); err != nil {
		return fmt.Errorf("%s points to missing x-source-file %q: %w", operationName, source, err)
	}
	return nil
}

func validateUniqueMappingKeys(root *yaml.Node) error {
	var walk func(*yaml.Node, string) error
	walk = func(node *yaml.Node, path string) error {
		if node == nil {
			return nil
		}
		if node.Kind == yaml.MappingNode {
			seen := make(map[string]struct{}, len(node.Content)/2)
			for i := 0; i < len(node.Content); i += 2 {
				key, value := node.Content[i], node.Content[i+1]
				if _, exists := seen[key.Value]; exists {
					return fmt.Errorf("duplicate YAML key %q at %s", key.Value, path)
				}
				seen[key.Value] = struct{}{}
				if err := walk(value, path+"/"+key.Value); err != nil {
					return err
				}
			}
			return nil
		}
		for i, child := range node.Content {
			if err := walk(child, fmt.Sprintf("%s/%d", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, "#")
}

func validatePathParameters(root, pathItem, operation *yaml.Node, path, method string) error {
	required := map[string]bool{}
	for _, match := range pathParameterPattern.FindAllStringSubmatch(path, -1) {
		required[match[1]] = true
	}
	if len(required) == 0 {
		return nil
	}
	declared := map[string]bool{}
	for _, node := range append(parameterNodes(root, mapValue(pathItem, "parameters")), parameterNodes(root, mapValue(operation, "parameters"))...) {
		name, in, ok := parameterIdentity(root, node)
		if ok && in == "path" && name != "" {
			declared[name] = true
		}
	}
	missing := make([]string, 0)
	for name := range required {
		if !declared[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("%s %s is missing path parameter declarations: %s", method, path, strings.Join(missing, ", "))
	}
	return nil
}

func parameterNodes(root, node *yaml.Node) []*yaml.Node {
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	result := make([]*yaml.Node, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if ref, ok := scalarValue(mapValue(item, "$ref")); ok {
			if resolved := resolvePointer(root, ref); resolved != nil {
				result = append(result, resolved)
			}
			continue
		}
		result = append(result, item)
	}
	return result
}

func parameterIdentity(root *yaml.Node, node *yaml.Node) (name, in string, ok bool) {
	if node == nil || node.Kind != yaml.MappingNode {
		return "", "", false
	}
	name, nameOK := scalarValue(mapValue(node, "name"))
	in, inOK := scalarValue(mapValue(node, "in"))
	return name, in, nameOK && inOK
}

func validateRefs(root *yaml.Node) error {
	var walk func(*yaml.Node) error
	walk = func(node *yaml.Node) error {
		if node == nil {
			return nil
		}
		if node.Kind == yaml.MappingNode {
			for i := 0; i < len(node.Content); i += 2 {
				key, value := node.Content[i], node.Content[i+1]
				if key.Value == "$ref" {
					ref, ok := scalarValue(value)
					if !ok || !strings.HasPrefix(ref, "#/") || resolvePointer(root, ref) == nil {
						return fmt.Errorf("unresolved local $ref %q", ref)
					}
				}
				if err := walk(value); err != nil {
					return err
				}
			}
			return nil
		}
		for _, child := range node.Content {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

func mapValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func resolvePointer(root *yaml.Node, ref string) *yaml.Node {
	if !strings.HasPrefix(ref, "#/") {
		return nil
	}
	node := root
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		node = mapValue(node, part)
		if node == nil {
			return nil
		}
	}
	return node
}

func scalarValue(node *yaml.Node) (string, bool) {
	if node == nil || node.Kind != yaml.ScalarNode {
		return "", false
	}
	return node.Value, true
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
