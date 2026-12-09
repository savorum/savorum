package main

import (
	"context"
	"errors"
	"io"

	api "github.com/savorum/savorum/internal/api/v1"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/configuration"
	"github.com/savorum/savorum/internal/importjob"
	"github.com/savorum/savorum/internal/preferences"
	"github.com/savorum/savorum/internal/print"
)

type schemaAssets struct{}

var _ api.AssetService = schemaAssets{}

func (schemaAssets) Derivative(context.Context, assets.ID, string) ([]byte, error) {
	return nil, errors.New("unexpected derivative request")
}

func (schemaAssets) Ingest(context.Context, io.Reader, assets.IngestOptions) (assets.Blob, error) {
	return assets.Blob{}, errors.New("schema-only service")
}

func (schemaAssets) Metadata(context.Context, assets.ID) (assets.Blob, error) {
	return assets.Blob{}, errors.New("schema-only service")
}

func (schemaAssets) Open(context.Context, assets.ID) (assets.Blob, io.ReadCloser, error) {
	return assets.Blob{}, nil, errors.New("schema-only service")
}

// schemaImportJobs registers the durable-import routes without being able to
// run one.
type schemaImportJobs struct{}

var _ api.ImportJobService = schemaImportJobs{}

func (schemaImportJobs) Start(context.Context, importjob.StartRequest) (importjob.Job, error) {
	return importjob.Job{}, errors.New("schema-only import job service")
}

func (schemaImportJobs) Get(context.Context, string) (importjob.Job, error) {
	return importjob.Job{}, errors.New("schema-only import job service")
}

func (schemaImportJobs) List(context.Context, importjob.ListOptions) ([]importjob.Job, int, error) {
	return nil, 0, errors.New("schema-only import job service")
}

func (schemaImportJobs) Items(context.Context, string, importjob.ItemListOptions) ([]importjob.Item, int, error) {
	return nil, 0, errors.New("schema-only import job service")
}

func (schemaImportJobs) Cancel(context.Context, string) (importjob.Job, error) {
	return importjob.Job{}, errors.New("schema-only import job service")
}

func (schemaImportJobs) Resume(context.Context, string) (importjob.Job, error) {
	return importjob.Job{}, errors.New("schema-only import job service")
}

type schemaHealth struct{}

func (schemaHealth) Ping(context.Context) error {
	return errors.New("schema-only health checker")
}

// schemaPrinter registers the print routes without generating anything.
type schemaPrinter struct{ print.Service }

var _ api.PrintService = (*schemaPrinter)(nil)

func (*schemaPrinter) RecipeLimit() int { return configuration.DefaultPrintRecipeLimit }

type schemaConfiguration struct{}

func (schemaConfiguration) Current(context.Context) (configuration.InstanceSettings, error) {
	return configuration.DefaultInstanceSettings(), nil
}

type schemaPreferences struct{}

func (schemaPreferences) Current(context.Context, string) (preferences.Record, error) {
	return preferences.Record{}, errors.New("schema-only service")
}

func (schemaPreferences) Replace(context.Context, string, uint64, preferences.Values) (preferences.Record, error) {
	return preferences.Record{}, errors.New("schema-only service")
}
