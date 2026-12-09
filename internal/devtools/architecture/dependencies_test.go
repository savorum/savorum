package architecture_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/savorum/savorum/"

// layer is what a package may depend on. A package may import packages of
// its own layer and of the layers its layer lists in reaches.
type layer string

const (
	// model packages hold data and rules. They never use HTTP or start
	// processes, directly or through another layer.
	model layer = "model"
	// service packages may call out over HTTP or run processes.
	service layer = "service"
	// storage packages persist the model.
	storage layer = "storage"
	// operations packages maintain an instance directly on its storage.
	operations layer = "operations"
	// transport packages serve HTTP and describe the API.
	transport layer = "transport"
	// composition wires every layer into the running application.
	composition layer = "composition"
	// testOnly packages support tests and cannot be imported by production layers.
	testOnly layer = "test"
)

var reaches = map[layer][]layer{
	model:       {model},
	service:     {model, service},
	storage:     {model, service, storage},
	operations:  {model, service, storage, operations},
	transport:   {model, service, transport},
	composition: {model, service, storage, operations, transport, composition},
	testOnly:    {model, service, storage, operations, transport, composition, testOnly},
}

// external lists imports from outside the module that a layer may not use.
var external = map[layer][]string{
	model:      {"net/http", "os/exec", "database/sql", "github.com/danielgtaylor/huma", "plugin"},
	service:    {"database/sql", "github.com/danielgtaylor/huma", "plugin"},
	storage:    {"net/http", "github.com/danielgtaylor/huma", "plugin"},
	operations: {"github.com/danielgtaylor/huma", "plugin"},
	transport:  {"database/sql", "plugin"},
}

// packages assigns every directory under internal to a layer. A new package
// fails this test until it is placed here.
var packages = map[string]layer{
	"access":                         model,
	"bookcodec":                      model,
	"bookcodec/v1":                   model,
	"buildinfo":                      model,
	"contextio":                      model,
	"jsonvalue":                      model,
	"contextkey":                     model,
	"configuration":                  model,
	"devtools/codegen":               model,
	"devtools/corpuscheck":           model,
	"devtools/interop/semanticdiff":  model,
	"devtools/srefcheckout":          model,
	"devtools/testfixture":           model,
	"discovery":                      model,
	"diskspace":                      model,
	"event":                          model,
	"federation":                     model,
	"idempotency":                    model,
	"identity":                       model,
	"ingredientparser":               model,
	"library":                        model,
	"pantry":                         model,
	"preferences":                    model,
	"resource":                       model,
	"recipe":                         model,
	"recipecodec":                    model,
	"recipecodec/v1":                 model,
	"recipetext":                     model,
	"recipetext/wording":             model,
	"devtools/pdfinspect":            testOnly,
	"sref":                           model,
	"sref/archivepolicy":             model,
	"sref/bundle":                    model,
	"sref/strictjson":                model,
	"storage/filepolicy":             model,
	"storage/stagedfile":             model,
	"units":                          model,
	"assets":                         service,
	"automation":                     service,
	"connect":                        service,
	"dnssd":                          service,
	"exchange":                       service,
	"export":                         service,
	"hosting":                        service,
	"hosting/standby":                service,
	"httpsecurity":                   service,
	"imaging":                        service,
	"importer":                       service,
	"importer/webrecipe":             service,
	"importer/webrecipe/boundedhtml": service,
	"jobruntime":                     service,
	"importjob":                      service,
	"meal":                           service,
	"meal/calendar":                  service,
	"memoryspace":                    service,
	"print":                          service,
	"render/typst":                   service,
	"render/typst/compiler":          service,
	"shopping":                       service,
	"storagebudget":                  service,
	"webhook":                        service,
	"storage/files":                  storage,
	"storage/sqlite":                 storage,
	"storage/sqlite/recipequery":     storage,
	"storage/sqlite/sqlitetest":      storage,
	"administration":                 operations,
	"administration/capacity":        operations,
	"devtools/scalefixture":          operations,
	"hosting/backupstream":           operations,
	"api/v1":                         transport,
	"devtools/contracttest":          transport,
	"routecatalog":                   transport,
	"transport/assistanthttp":        transport,
	"transport/accounthttp":          transport,
	"transport/discoveryhttp":        transport,
	"transport/federationhttp":       transport,
	"webui":                          transport,
	"app":                            composition,
	"devtools/architecture":          testOnly,
	"devtools/interop":               testOnly,
}

// narrower lists further imports forbidden to single packages.
var narrower = map[string][]string{
	"recipe":                {"internal/library"},
	"library":               {"net/http"},
	"recipecodec":           {"internal/library", "internal/units"},
	"importer":              {"internal/library"},
	"print":                 {"net/http", "internal/render/typst"},
	"render/typst":          {"internal/library", "os/exec"},
	"render/typst/compiler": {"internal/library"},
}

type goFile struct {
	path    string
	test    bool
	imports []string
}

func TestEveryPackageImportsOnlyWhatItsLayerAllows(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	directories := internalPackages(t, root)

	for directory := range packages {
		if !slices.Contains(directories, directory) {
			t.Errorf("internal/%s is classified but does not exist", directory)
		}
	}

	for _, directory := range directories {
		own, classified := packages[directory]
		if !classified {
			t.Errorf("internal/%s has no layer; add it to packages", directory)
			continue
		}

		for _, file := range sourceFiles(t, filepath.Join(root, "internal", directory)) {
			if file.test {
				continue
			}

			for _, imported := range file.imports {
				if reason := forbidden(directory, own, imported); reason != "" {
					t.Errorf("%s imports %s: %s", file.path, imported, reason)
				}
			}
		}
	}
}

func forbidden(directory string, own layer, imported string) string {
	if target, internal := strings.CutPrefix(imported, module+"internal/"); internal {
		if directory == "recipecodec/v1" && target != "recipe" {
			return "stored v1 types can only share internal/recipe"
		}

		if other, known := packages[target]; known && !slices.Contains(reaches[own], other) {
			return string(own) + " packages cannot depend on " + string(other) + " packages"
		}
	}

	for _, prefix := range external[own] {
		if within(imported, prefix) {
			return string(own) + " packages cannot use it"
		}
	}

	for _, prefix := range narrower[directory] {
		if within(imported, prefix) || within(imported, module+prefix) {
			return "internal/" + directory + " cannot use it"
		}
	}

	return ""
}

// Production code never opens the in-memory test aggregate of every store.
func TestOnlyTestsUseTheStoreTestAggregate(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	for _, base := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, base), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.IsDir() || entry.Name() == "testdata" {
				return err
			}

			for _, file := range sourceFiles(t, path) {
				if !file.test && slices.Contains(file.imports, module+"internal/storage/sqlite/sqlitetest") {
					t.Errorf("%s imports sqlitetest outside a test", file.path)
				}
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func within(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func internalPackages(t *testing.T, root string) []string {
	t.Helper()

	var directories []string

	base := filepath.Join(root, "internal")

	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() && entry.Name() == "testdata" {
			return filepath.SkipDir
		}

		if entry.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}

		relative, err := filepath.Rel(base, filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}

		if relative = filepath.ToSlash(relative); !slices.Contains(directories, relative) {
			directories = append(directories, relative)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return directories
}

func sourceFiles(t *testing.T, directory string) []goFile {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	var files []goFile

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".go" {
			continue
		}

		path := filepath.Join(directory, entry.Name())

		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}

		file := goFile{path: path, test: strings.HasSuffix(entry.Name(), "_test.go")}

		for _, imported := range parsed.Imports {
			value, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				t.Fatal(err)
			}

			file.imports = append(file.imports, value)
		}

		files = append(files, file)
	}

	return files
}

func moduleRoot(t *testing.T) string {
	t.Helper()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("determine test source location")
	}

	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", "..", ".."))
}
