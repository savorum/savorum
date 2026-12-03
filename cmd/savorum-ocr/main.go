// Command savorum-ocr runs PaddleOCR text detection and recognition over one
// or more staged images and writes JSON text boxes to stdout.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/savorum/savorum/cmd/savorum-ocr/internal/paddleocr"
)

func main() {
	defaultModels := os.Getenv("SAVORUM_OCR_MODELS")
	if defaultModels == "" {
		defaultModels = "/usr/share/savorum-ocr"
	}

	modelDir := flag.String("models", defaultModels, "directory holding PaddleOCR ONNX models")
	lang := flag.String("lang", "eng", "language code or BCP 47 tag")
	detLimit := flag.Int("det", 960, "longest side in pixels for text detection")
	listLangs := flag.Bool("list-langs", false, "print available OCR language codes and exit")

	flag.Parse()

	if *listLangs {
		for _, code := range paddleocr.AvailableLanguages(*modelDir) {
			fmt.Println(code)
		}

		return
	}

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: savorum-ocr [-models dir] [-lang code] [-det px] <image> [image...]")
		os.Exit(2)
	}

	pages, err := paddleocr.RecognizeImages(flag.Args(), paddleocr.Options{
		ModelDir: *modelDir,
		Language: *lang,
		DetLimit: *detLimit,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for i := range pages {
		if pages[i] == nil {
			pages[i] = []paddleocr.TextBox{}
		}
	}

	var payload any = pages
	if len(pages) == 1 {
		payload = pages[0]
	}

	if err := json.NewEncoder(os.Stdout).Encode(payload); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
