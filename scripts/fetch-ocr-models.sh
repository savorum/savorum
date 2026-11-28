#!/bin/sh
# Downloads pinned RapidOCR ONNX models and Tesseract language packs into the
# target directory. Each file is tried from its mirrors in order and accepted
# only when it matches scripts/ocr-models.sha256.
set -eu

dest="${1:?usage: fetch-ocr-models.sh TARGET_DIR}"
script_dir="$(cd "$(dirname "$0")" && pwd)"
checksums="${script_dir}/ocr-models.sha256"

rapidocr_modelscope="https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx"
# Hugging Face copies of the same RapidOCR files, pinned to commits.
rapidocr_hf_v6="https://huggingface.co/mpribadi/Docling-RapidOcr/resolve/22a0dcead2b7c3fbc9c435a979fd4fce4951c6c6/onnx"
rapidocr_hf_v6_flat="https://huggingface.co/lujihong/rapidocr-onnx/resolve/f53ed6355bcf792cfea41be0dcbb1482f0faeeb6"
rapidocr_hf_v5="https://huggingface.co/sukode/RapidOCR/resolve/327b631738f91239c310a1b848c5dbd6a7f41690/onnx"
rapidocr_hf_v5_alt="https://huggingface.co/dev4fromrds/rapidocr/resolve/cf2ed1eb08c5853f254c973242a24129e369b83a/onnx"

tessdata_github="https://raw.githubusercontent.com/tesseract-ocr"
tessdata_jsdelivr="https://cdn.jsdelivr.net/gh/tesseract-ocr"

mkdir -p "${dest}/tessdata"

# fetch NAME URL... downloads NAME (a path in ocr-models.sha256) from the first
# URL whose content matches the pinned hash.
fetch() {
  name="$1"
  shift
  expected="$(awk -v n="${name}" '$2 == n { print $1 }' "${checksums}")"
  if [ -z "${expected}" ]; then
    echo "fetch-ocr-models: no checksum for ${name}" >&2
    exit 1
  fi
  out="${dest}/${name}"
  for url in "$@"; do
    if curl --fail --silent --show-error --location \
      --connect-timeout 20 --max-time 600 --retry 3 --retry-delay 2 \
      --output "${out}.part" "${url}"; then
      actual="$(sha256sum "${out}.part" | cut -d ' ' -f 1)"
      if [ "${actual}" = "${expected}" ]; then
        mv "${out}.part" "${out}"
        return 0
      fi
      echo "fetch-ocr-models: checksum mismatch for ${name} from ${url}" >&2
    else
      echo "fetch-ocr-models: download failed for ${name} from ${url}" >&2
    fi
    rm -f "${out}.part"
  done
  echo "fetch-ocr-models: no mirror provided ${name}" >&2
  exit 1
}

fetch PP-OCRv6_det_small.onnx \
  "${rapidocr_modelscope}/PP-OCRv6/det/PP-OCRv6_det_small.onnx" \
  "${rapidocr_hf_v6}/PP-OCRv6/det/PP-OCRv6_det_small.onnx" \
  "${rapidocr_hf_v6_flat}/PP-OCRv6_det_small.onnx"
fetch PP-OCRv6_rec_small.onnx \
  "${rapidocr_modelscope}/PP-OCRv6/rec/PP-OCRv6_rec_small.onnx" \
  "${rapidocr_hf_v6}/PP-OCRv6/rec/PP-OCRv6_rec_small.onnx" \
  "${rapidocr_hf_v6_flat}/PP-OCRv6_rec_small.onnx"
fetch ch_PP-OCRv5_det_mobile.onnx \
  "${rapidocr_modelscope}/PP-OCRv5/det/ch_PP-OCRv5_det_mobile.onnx" \
  "${rapidocr_hf_v5}/PP-OCRv5/det/ch_PP-OCRv5_det_mobile.onnx" \
  "${rapidocr_hf_v5_alt}/PP-OCRv5/det/ch_PP-OCRv5_mobile_det.onnx"
for lang in el eslav korean th; do
  fetch "${lang}_PP-OCRv5_rec_mobile.onnx" \
    "${rapidocr_modelscope}/PP-OCRv5/rec/${lang}_PP-OCRv5_rec_mobile.onnx" \
    "${rapidocr_hf_v5}/PP-OCRv5/rec/${lang}_PP-OCRv5_rec_mobile.onnx" \
    "${rapidocr_hf_v5_alt}/PP-OCRv5/rec/${lang}_PP-OCRv5_rec_mobile_infer.onnx"
done

fetch tessdata/ara.traineddata \
  "${tessdata_github}/tessdata_best/4.1.0/ara.traineddata" \
  "${tessdata_jsdelivr}/tessdata_best@4.1.0/ara.traineddata"
for lang in deu eng heb; do
  fetch "tessdata/${lang}.traineddata" \
    "${tessdata_github}/tessdata_fast/4.1.0/${lang}.traineddata" \
    "${tessdata_jsdelivr}/tessdata_fast@4.1.0/${lang}.traineddata"
done

(cd "${dest}" && sha256sum -c "${checksums}")
