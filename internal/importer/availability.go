package importer

import (
	"os/exec"
	"runtime"
)

// AvailableFormats reports declarations supported by this runtime. Registered
// adapters remain available for explicit imports and descriptive failure reports.
func (r Registry) AvailableFormats() []Format {
	available := []Format{}

	for _, adapter := range r.adapters {
		format, enabled := adapter.AvailableFormat()
		if enabled {
			available = append(available, discoveryFormat(format))
		}
	}

	return available
}

// AvailableFormat distinguishes local native tools from supplied OCR providers.
func (a documentAdapter) AvailableFormat() (Format, bool) {
	if a.OCR != nil {
		return a.Format(), true
	}

	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return Format{}, false
	}

	return a.formatForTools(func(name string) bool { _, err := exec.LookPath(name); return err == nil })
}

func (a documentAdapter) formatForTools(present func(string) bool) (Format, bool) {
	if !present("/bin/sh") {
		return Format{}, false
	}

	format := a.Format()
	format.Extensions = nil

	format.MediaTypes = nil
	if present("pdfinfo") && present("pdftotext") {
		format.Extensions = append(format.Extensions, ".pdf")
		format.MediaTypes = append(format.MediaTypes, "application/pdf")
	}

	if present("savorum-ocr") || present("tesseract") {
		format.Extensions = append(format.Extensions, documentImageExtensions...)
		format.MediaTypes = append(format.MediaTypes, documentImageMediaTypes...)
	}

	if len(format.Extensions) == 1 {
		format.Name = "PDF"
	} else if !present("pdfinfo") || !present("pdftotext") {
		format.Name = "Image"
	}

	return format, len(format.Extensions) > 0
}
