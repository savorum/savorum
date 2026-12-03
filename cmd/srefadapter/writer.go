package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
	"github.com/savorum/savorum/internal/sref/bundle"
)

// packageRequest is what a package fixture asks the writer to produce: a
// recipe and the bytes of each asset it declares. The fixture is opened only
// far enough to recover that request, so refusing it is the writer's decision.
type packageRequest struct {
	document recipe.Document
	assets   []sref.PackageAsset
}

// writeArchive answers a package-writer or bundle-writer case. What was
// written is read back with Savorum's own reader before it is returned.
func writeArchive(capability string, data []byte) answer {
	var (
		written []byte
		err     error
	)

	if capability == "package-writer" {
		written, err = writePackage(data)
		if err == nil {
			_, err = sref.ReadPackage(written, sref.DefaultLimits())
		}
	} else {
		written, err = writeBundle(data)
		if err == nil {
			err = readBundle(written)
		}
	}

	if request, ok := errors.AsType[*requestError](err); ok {
		return answer{Outcome: "unsupported", Detail: request.Error()}
	}

	if err != nil {
		return rejected(err)
	}

	return answer{Outcome: "accepted", Artifact: base64.StdEncoding.EncodeToString(written), ArtifactEncoding: "base64"}
}

func writePackage(data []byte) ([]byte, error) {
	request, err := readPackageRequest(data)
	if err != nil {
		return nil, err
	}

	return sref.WritePackage(request.document, request.assets)
}

func writeBundle(data []byte) ([]byte, error) {
	entries, err := openRequest(data)
	if err != nil {
		return nil, err
	}

	var manifest struct {
		Recipes []struct {
			Path string `json:"path"`
		} `json:"recipes"`
	}
	if err := readJSON(entries, "manifest.json", &manifest); err != nil {
		return nil, err
	}

	var output bytes.Buffer

	writer := bundle.NewWriter(&output)

	for _, member := range manifest.Recipes {
		memberBytes, err := readEntry(entries, member.Path)
		if err != nil {
			return nil, err
		}

		request, err := readPackageRequest(memberBytes)
		if err != nil {
			return nil, err
		}

		if err := writer.Add(string(request.document.ID), func(destination io.Writer) error {
			contents := make([]sref.AssetContent, 0, len(request.assets))
			for _, asset := range request.assets {
				contents = append(contents, sref.AssetContent{
					ID: asset.ID, Path: asset.Path, MediaType: asset.MediaType, SHA256: asset.SHA256,
					Size: int64(len(asset.Bytes)), Open: openBytes(asset.Bytes),
				})
			}

			return sref.WritePackageTo(destination, request.document, contents)
		}); err != nil {
			return nil, err
		}
	}

	if err := writer.Close(); err != nil {
		return nil, err
	}

	return output.Bytes(), nil
}

func openBytes(data []byte) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
}

func readPackageRequest(data []byte) (packageRequest, error) {
	entries, err := openRequest(data)
	if err != nil {
		return packageRequest{}, err
	}

	var manifest struct {
		Recipe struct {
			Path string `json:"path"`
		} `json:"recipe"`
		Assets []struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"assets"`
	}
	if err := readJSON(entries, "manifest.json", &manifest); err != nil {
		return packageRequest{}, err
	}

	recipeBytes, err := readEntry(entries, manifest.Recipe.Path)
	if err != nil {
		return packageRequest{}, err
	}

	document, err := sref.Decode(recipeBytes)
	if err != nil {
		return packageRequest{}, err
	}

	paths := make(map[string]string, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		paths[asset.ID] = asset.Path
	}

	assets := make([]sref.PackageAsset, 0, len(document.Assets))
	for _, declared := range document.Assets {
		body, err := readEntry(entries, paths[declared.ID])
		if err != nil {
			return packageRequest{}, err
		}

		assets = append(assets, sref.PackageAsset{
			ID: declared.ID, Path: declared.Path, MediaType: declared.MediaType, SHA256: declared.SHA256, Bytes: body,
		})
	}

	return packageRequest{document: document, assets: assets}, nil
}

// requestError means the fixture could not be opened as a writer request, so
// nothing was asked of the writer.
type requestError struct{ err error }

func (e *requestError) Error() string { return e.err.Error() }

func (e *requestError) Unwrap() error { return e.err }

func requestFailure(format string, arguments ...any) error {
	return &requestError{err: fmt.Errorf(format, arguments...)}
}

// requestLimits bound how much of a fixture the adapter expands while
// recovering a writer request.
const (
	requestEntries = 10_002
	requestBytes   = 64 << 20
)

func openRequest(data []byte) (map[string]*zip.File, error) {
	if err := archivepolicy.Preflight(data, requestEntries, 8<<20); err != nil {
		return nil, requestFailure("the writer request is not a readable archive: %w", err)
	}

	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, requestFailure("the writer request is not a readable archive: %w", err)
	}

	entries := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		entries[file.Name] = file
	}

	return entries, nil
}

func readEntry(entries map[string]*zip.File, name string) ([]byte, error) {
	file, held := entries[name]
	if !held {
		return nil, requestFailure("the writer request has no entry %q", name)
	}

	opened, err := file.Open()
	if err != nil {
		return nil, requestFailure("open %q: %w", name, err)
	}
	defer opened.Close()

	body, err := io.ReadAll(io.LimitReader(opened, requestBytes+1))
	if err != nil {
		return nil, requestFailure("read %q: %w", name, err)
	}

	if len(body) > requestBytes {
		return nil, requestFailure("the writer request has an entry larger than the adapter reads")
	}

	return body, nil
}

func readJSON(entries map[string]*zip.File, name string, destination any) error {
	body, err := readEntry(entries, name)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(body, destination); err != nil {
		return requestFailure("decode %q: %w", name, err)
	}

	return nil
}
