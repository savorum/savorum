//go:build cgo && onnxruntime

package paddleocr

/*
#cgo CFLAGS: -I/usr/include/onnxruntime -O2
#cgo LDFLAGS: -lonnxruntime
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <onnxruntime_c_api.h>

static const OrtApi *ort_api;
static OrtEnv *ort_env;
static OrtSessionOptions *ort_opts;
static OrtMemoryInfo *ort_meminfo;

static char *ort_take(OrtStatus *s) {
	if (!s) return NULL;
	char *m = strdup(ort_api->GetErrorMessage(s));
	ort_api->ReleaseStatus(s);
	return m;
}

static char *ort_init(void) {
	char *e;
	ort_api = OrtGetApiBase()->GetApi(ORT_API_VERSION);
	if (!ort_api) return strdup("ONNX Runtime API version unavailable");
	if ((e = ort_take(ort_api->CreateEnv(ORT_LOGGING_LEVEL_ERROR, "savorum-ocr", &ort_env)))) return e;
	if ((e = ort_take(ort_api->CreateSessionOptions(&ort_opts)))) return e;
	if ((e = ort_take(ort_api->SetIntraOpNumThreads(ort_opts, 1)))) return e;
	if ((e = ort_take(ort_api->SetInterOpNumThreads(ort_opts, 1)))) return e;
	if ((e = ort_take(ort_api->DisableCpuMemArena(ort_opts)))) return e;
	if ((e = ort_take(ort_api->DisableMemPattern(ort_opts)))) return e;
	if ((e = ort_take(ort_api->SetSessionExecutionMode(ort_opts, ORT_SEQUENTIAL)))) return e;
	return ort_take(ort_api->CreateCpuMemoryInfo(OrtArenaAllocator, OrtMemTypeDefault, &ort_meminfo));
}

static char *ort_open(const char *path, OrtSession **out) {
	return ort_take(ort_api->CreateSession(ort_env, path, ort_opts, out));
}

static void ort_close(OrtSession *s) { ort_api->ReleaseSession(s); }

static char *ort_meta(OrtSession *s, const char *key) {
	OrtModelMetadata *md = NULL;
	OrtAllocator *alloc = NULL;
	char *val = NULL, *copy = NULL;
	if (ort_api->GetAllocatorWithDefaultOptions(&alloc) || ort_api->SessionGetModelMetadata(s, &md)) return NULL;
	if (!ort_api->ModelMetadataLookupCustomMetadataMap(md, alloc, key, &val) && val) {
		copy = strdup(val);
		ort_api->AllocatorFree(alloc, val);
	}
	ort_api->ReleaseModelMetadata(md);
	return copy;
}

// Runs a single-input, single-output float32 session. When ctc != 0, writes
// per-timestep argmax IDs and scores directly from ONNX Runtime's buffer;
// otherwise copies raw float output into *raw_out.
static char *ort_exec(OrtSession *s, float *in, int64_t *shape, size_t ndim, int ctc,
                      float **raw_out, int64_t *oshape, size_t *ondim,
                      int32_t **ctc_ids, float **ctc_probs) {
	char *e = NULL, *iname = NULL, *oname = NULL;
	OrtAllocator *alloc = NULL;
	OrtValue *input = NULL, *output = NULL;
	OrtTensorTypeAndShapeInfo *info = NULL;
	size_t n = 1, count = 0;
	float *data = NULL;
	for (size_t i = 0; i < ndim; i++) n *= (size_t)shape[i];
	if ((e = ort_take(ort_api->GetAllocatorWithDefaultOptions(&alloc)))) return e;
	if ((e = ort_take(ort_api->SessionGetInputName(s, 0, alloc, &iname)))) return e;
	if ((e = ort_take(ort_api->SessionGetOutputName(s, 0, alloc, &oname)))) goto done;
	if ((e = ort_take(ort_api->CreateTensorWithDataAsOrtValue(
	         ort_meminfo, in, n * sizeof(float), shape, ndim, ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT, &input)))) goto done;
	{
		const char *in_names[] = {iname}, *out_names[] = {oname};
		if ((e = ort_take(ort_api->Run(s, NULL, in_names, (const OrtValue *const *)&input, 1, out_names, 1, &output)))) goto done;
	}
	if ((e = ort_take(ort_api->GetTensorTypeAndShape(output, &info)))) goto done;
	if ((e = ort_take(ort_api->GetDimensionsCount(info, ondim)))) goto done;
	if (*ondim > 8 || (ctc && *ondim != 3)) { e = strdup("unexpected output rank"); goto done; }
	if ((e = ort_take(ort_api->GetDimensions(info, oshape, *ondim)))) goto done;
	if ((e = ort_take(ort_api->GetTensorShapeElementCount(info, &count)))) goto done;
	if ((e = ort_take(ort_api->GetTensorMutableData(output, (void **)&data)))) goto done;
	if (!ctc) {
		*raw_out = malloc(count * sizeof(float));
		if (!*raw_out) { e = strdup("out of memory"); goto done; }
		memcpy(*raw_out, data, count * sizeof(float));
	} else {
		int64_t batch = oshape[0], steps = oshape[1], classes = oshape[2];
		size_t total = (size_t)(batch * steps);
		int32_t *ids = malloc(total * sizeof(int32_t));
		float *probs = malloc(total * sizeof(float));
		if (!ids || !probs) { free(ids); free(probs); e = strdup("out of memory"); goto done; }
		for (int64_t i = 0; i < batch * steps; i++) {
			const float *row = data + i * classes;
			int32_t best = 0;
			float best_val = row[0];
			for (int64_t k = 1; k < classes; k++) {
				if (row[k] > best_val) { best_val = row[k]; best = (int32_t)k; }
			}
			ids[i] = best;
			probs[i] = best_val;
		}
		*ctc_ids = ids;
		*ctc_probs = probs;
	}
done:
	if (info) ort_api->ReleaseTensorTypeAndShapeInfo(info);
	if (output) ort_api->ReleaseValue(output);
	if (input) ort_api->ReleaseValue(input);
	if (iname) ort_api->AllocatorFree(alloc, iname);
	if (oname) ort_api->AllocatorFree(alloc, oname);
	return e;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

var (
	ortInitOnce sync.Once
	ortInitErr  error
)

type ortSession struct{ s *C.OrtSession }

func ortError(msg *C.char) error {
	if msg == nil {
		return nil
	}

	defer C.free(unsafe.Pointer(msg))

	return errors.New(C.GoString(msg))
}

// OpenORTSession loads an ONNX model through the local ONNX Runtime library.
func OpenORTSession(path string) (Session, error) {
	ortInitOnce.Do(func() { ortInitErr = ortError(C.ort_init()) })
	if ortInitErr != nil {
		return nil, fmt.Errorf("initialize ONNX Runtime: %w", ortInitErr)
	}

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var s *C.OrtSession
	if err := ortError(C.ort_open(cpath, &s)); err != nil {
		return nil, fmt.Errorf("open ONNX model %s: %w", path, err)
	}

	return &ortSession{s: s}, nil
}

func (s *ortSession) Close() {
	if s.s != nil {
		C.ort_close(s.s)
		s.s = nil
	}
}

func (s *ortSession) Metadata(key string) string {
	ckey := C.CString(key)
	defer C.free(unsafe.Pointer(ckey))

	val := C.ort_meta(s.s, ckey)
	if val == nil {
		return ""
	}

	defer C.free(unsafe.Pointer(val))

	return C.GoString(val)
}

func (s *ortSession) Run(in []float32, shape []int64) ([]float32, []int64, error) {
	if len(in) == 0 || len(shape) == 0 {
		return nil, nil, errors.New("empty ONNX input tensor")
	}

	var (
		out    *C.float
		oshape [8]C.int64_t
		ondim  C.size_t
	)

	err := ortError(C.ort_exec(s.s, (*C.float)(unsafe.Pointer(&in[0])), (*C.int64_t)(unsafe.Pointer(&shape[0])), C.size_t(len(shape)), 0, &out, &oshape[0], &ondim, nil, nil))
	if err != nil {
		return nil, nil, err
	}

	defer C.free(unsafe.Pointer(out))

	dims := make([]int64, int(ondim))
	count := 1

	for i := range dims {
		dims[i] = int64(oshape[i])
		count *= int(dims[i])
	}

	res := make([]float32, count)
	copy(res, unsafe.Slice((*float32)(unsafe.Pointer(out)), count))

	return res, dims, nil
}

func (s *ortSession) RunCTC(in []float32, shape []int64) ([]int32, []float32, int, int, error) {
	if len(in) == 0 || len(shape) == 0 {
		return nil, nil, 0, 0, errors.New("empty ONNX CTC input tensor")
	}

	var (
		ids    *C.int32_t
		probs  *C.float
		oshape [8]C.int64_t
		ondim  C.size_t
	)

	err := ortError(C.ort_exec(s.s, (*C.float)(unsafe.Pointer(&in[0])), (*C.int64_t)(unsafe.Pointer(&shape[0])), C.size_t(len(shape)), 1, nil, &oshape[0], &ondim, &ids, &probs))
	if err != nil {
		return nil, nil, 0, 0, err
	}

	defer C.free(unsafe.Pointer(ids))
	defer C.free(unsafe.Pointer(probs))

	batch, steps := int(oshape[0]), int(oshape[1])
	goIDs := make([]int32, batch*steps)
	goProbs := make([]float32, batch*steps)
	copy(goIDs, unsafe.Slice((*int32)(unsafe.Pointer(ids)), len(goIDs)))
	copy(goProbs, unsafe.Slice((*float32)(unsafe.Pointer(probs)), len(goProbs)))

	return goIDs, goProbs, batch, steps, nil
}
