// Package schematest — проверка JSON по схемам контракта из api/ в тестах:
// сериализованные DTO должны проходить схемы api/schemas/*.yaml и
// api/ws/protocol.yaml. Используется только из _test.go, в бинарник не попадает.
//
// Схемы лежат в YAML, поэтому загрузчик читает файлы сам и переводит YAML в
// JSON. Форматы (uuid, date-time, email, uri) проверяются, неизвестные
// ключевые слова (format: int64, x-enum-varnames) игнорируются.
package schematest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

var (
	compilerOnce sync.Once
	compiler     *jsonschema.Compiler
	compilerErr  error
	compileMu    sync.Mutex
	apiDir       string
)

// Schema компилирует схему по ссылке относительно каталога api/, например
// "schemas/Message.yaml" или "ws/protocol.yaml#/definitions/ServerReady".
func Schema(t testing.TB, ref string) *jsonschema.Schema {
	t.Helper()
	compilerOnce.Do(initCompiler)
	if compilerErr != nil {
		t.Fatalf("schema compiler: %v", compilerErr)
	}
	file, fragment, _ := strings.Cut(ref, "#")
	loc := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(apiDir, file))}).String()
	if fragment != "" {
		loc += "#" + fragment
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	s, err := compiler.Compile(loc)
	if err != nil {
		t.Fatalf("compile schema %s: %v", ref, err)
	}
	return s
}

// Validate сериализует v в JSON и проверяет по схеме ref.
func Validate(t testing.TB, ref string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	ValidateJSON(t, ref, raw)
}

// ValidateJSON проверяет готовый JSON по схеме ref.
func ValidateJSON(t testing.TB, ref string, raw []byte) {
	t.Helper()
	if err := Check(t, ref, raw); err != nil {
		t.Errorf("JSON does not match %s: %v\n%s", ref, err, raw)
	}
}

// Check возвращает ошибку валидации вместо провала теста (для негативных проверок).
func Check(t testing.TB, ref string, raw []byte) error {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse JSON: %v", err)
	}
	return Schema(t, ref).Validate(inst)
}

// LoadYAML читает YAML-файл из api/ как обобщённое JSON-значение.
func LoadYAML(t testing.TB, file string) any {
	t.Helper()
	compilerOnce.Do(initCompiler)
	if compilerErr != nil {
		t.Fatalf("schema compiler: %v", compilerErr)
	}
	doc, err := loadYAMLFile(filepath.Join(apiDir, file))
	if err != nil {
		t.Fatalf("load %s: %v", file, err)
	}
	return doc
}

func initCompiler() {
	dir, err := findAPIDir()
	if err != nil {
		compilerErr = err
		return
	}
	apiDir = dir
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	c.UseLoader(yamlLoader{})
	compiler = c
}

// findAPIDir ищет каталог api/ в корне модуля, поднимаясь от текущего каталога.
func findAPIDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			api := filepath.Join(dir, "api")
			if _, err := os.Stat(api); err != nil {
				return "", fmt.Errorf("api directory next to go.mod: %w", err)
			}
			return api, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above working directory")
		}
		dir = parent
	}
}

// yamlLoader загружает file:// схемы в YAML (JSON — частный случай YAML).
type yamlLoader struct{}

func (yamlLoader) Load(loc string) (any, error) {
	u, err := url.Parse(loc)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "file" {
		return nil, fmt.Errorf("only local schemas are allowed, got %s", loc)
	}
	return loadYAMLFile(filepath.FromSlash(u.Path))
}

func loadYAMLFile(path string) (any, error) {
	data, err := os.ReadFile(path) //nolint:gosec // путь — файл контракта в репозитории
	if err != nil {
		return nil, err
	}
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse yaml %s: %w", path, err)
	}
	// Через JSON: числа становятся json.Number, ключи — строками, как ждёт jsonschema.
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("convert %s to json: %w", path, err)
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
}
