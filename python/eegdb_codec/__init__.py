"""Python 封装：通过 ctypes 调用 EEGDB 只读原生解码库。

常量来自 _constants.py（make gen 生成）；原生库由 make codec-shared / codec-wheel 提供。
Python 侧只做读路径；写入仍走 EEGDB TCP 上传。
"""

from ._constants import (
    ALGO_DCT_LOSSY,
    ALGO_DELTA_BITPACK,
    ALGO_DELTA_OF_DELTA_S8B,
    ALGO_DWT_LOSSY,
    ALGO_FLAC,
    ALGO_FRAME_BITPACK,
    ALGO_GORILLA_XOR,
    ALGO_LZ4,
    ALGO_NONE,
    ALGO_PREDICTIVE_RICE,
    ALGO_WAVPACK,
    ALGO_ZSTD,
    CABI_ERR_DECODE,
    CABI_ERR_INVALID_ARGUMENT,
    CABI_ERR_OUTPUT_TOO_SMALL,
    CABI_ERR_UNSUPPORTED,
    CABI_OK,
    CABI_VERSION,
    DT_FLOAT32,
    DT_FLOAT64,
    DT_INT16,
    DT_INT24,
    DT_INT64,
    DT_EVENT,
)
from ._native import (
    EEGDBCodec,
    CodecError,
    find_codec_library,
    numpy_dtype,
)

__all__ = [
    "ALGO_DCT_LOSSY",
    "ALGO_DELTA_BITPACK",
    "ALGO_DELTA_OF_DELTA_S8B",
    "ALGO_DWT_LOSSY",
    "ALGO_FLAC",
    "ALGO_FRAME_BITPACK",
    "ALGO_GORILLA_XOR",
    "ALGO_LZ4",
    "ALGO_NONE",
    "ALGO_PREDICTIVE_RICE",
    "ALGO_WAVPACK",
    "ALGO_ZSTD",
    "CABI_ERR_DECODE",
    "CABI_ERR_INVALID_ARGUMENT",
    "CABI_ERR_OUTPUT_TOO_SMALL",
    "CABI_ERR_UNSUPPORTED",
    "CABI_OK",
    "CABI_VERSION",
    "DT_EVENT",
    "DT_FLOAT32",
    "DT_FLOAT64",
    "DT_INT16",
    "DT_INT24",
    "DT_INT64",
    "EEGDBCodec",
    "CodecError",
    "find_codec_library",
    "numpy_dtype",
]
