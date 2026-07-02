"""ctypes bindings for the EEGDB native read codec."""

from __future__ import annotations

import ctypes
import os
import platform
from pathlib import Path
from typing import Optional

import numpy as np

DT_INT16 = 0x01
DT_INT24 = 0x02
DT_FLOAT32 = 0x03
DT_FLOAT64 = 0x04
DT_INT64 = 0x05

ALGO_NONE = 0x00
ALGO_DELTA_BITPACK = 0x01
ALGO_DELTA_OF_DELTA_S8B = 0x02
ALGO_GORILLA_XOR = 0x03
ALGO_FRAME_BITPACK = 0x05
ALGO_LZ4 = 0x10
ALGO_ZSTD = 0x11
ALGO_FLAC = 0x12
ALGO_WAVPACK = 0x13
ALGO_DWT_LOSSY = 0x15
ALGO_DCT_LOSSY = 0x16
ALGO_PREDICTIVE_RICE = 0x17


class CodecError(RuntimeError):
    pass


class EEGDBCodec:
    def __init__(self, library_path: Optional[str] = None):
        path = library_path or find_codec_library()
        if not path:
            raise CodecError(
                "EEGDB codec shared library not found. Set EEGDB_CODEC_LIB or build "
                "cmd/eegdb-codec with: make codec-shared"
            )
        self.path = path
        self.lib = ctypes.CDLL(path)
        self.lib.EEGDBCodecVersion.argtypes = []
        self.lib.EEGDBCodecVersion.restype = ctypes.c_uint32
        self.lib.EEGDBCodecAlgoSupported.argtypes = [ctypes.c_uint8, ctypes.c_uint8]
        self.lib.EEGDBCodecAlgoSupported.restype = ctypes.c_int
        self.lib.EEGDBCodecDecode.argtypes = [
            ctypes.c_uint8,
            ctypes.c_uint8,
            ctypes.c_int,
            ctypes.c_void_p,
            ctypes.c_int,
            ctypes.c_void_p,
            ctypes.c_int,
            ctypes.POINTER(ctypes.c_int),
        ]
        self.lib.EEGDBCodecDecode.restype = ctypes.c_int

    def version(self) -> int:
        return int(self.lib.EEGDBCodecVersion())

    def supports(self, data_type: int, algo: int) -> bool:
        return bool(self.lib.EEGDBCodecAlgoSupported(ctypes.c_uint8(data_type), ctypes.c_uint8(algo)))

    def decode(self, data_type: int, algo: int, sample_count: int, payload: bytes) -> np.ndarray:
        if sample_count < 0:
            raise CodecError("sample_count must be non-negative")
        if not self.supports(data_type, algo):
            raise CodecError(f"unsupported EEGDB codec combination: data_type={data_type} algo={algo}")

        dtype = numpy_dtype(data_type)
        out_cap = int(sample_count) * np.dtype(dtype).itemsize
        out_buf = ctypes.create_string_buffer(out_cap)
        out_len = ctypes.c_int(0)
        in_buf = ctypes.create_string_buffer(payload, len(payload)) if payload else None
        in_ptr = ctypes.cast(in_buf, ctypes.c_void_p) if in_buf is not None else None
        code = self.lib.EEGDBCodecDecode(
            ctypes.c_uint8(data_type),
            ctypes.c_uint8(algo),
            ctypes.c_int(sample_count),
            in_ptr,
            ctypes.c_int(len(payload)),
            ctypes.cast(out_buf, ctypes.c_void_p),
            ctypes.c_int(out_cap),
            ctypes.byref(out_len),
        )
        if code != 0:
            raise CodecError(f"EEGDB codec decode failed with code {code}")
        raw = out_buf.raw[: out_len.value]
        return np.frombuffer(raw, dtype=dtype, count=sample_count).copy()


def find_codec_library() -> str:
    env = os.environ.get("EEGDB_CODEC_LIB")
    if env:
        return env
    system = platform.system().lower()
    names = {
        "windows": ["eegdbcodec.dll", "libeegdbcodec.dll"],
        "linux": ["libeegdbcodec.so", "eegdbcodec.so"],
        "darwin": ["libeegdbcodec.dylib", "eegdbcodec.dylib"],
    }.get(system, ["libeegdbcodec.so"])
    here = Path(__file__).resolve()
    roots = [
        Path.cwd(),
        here.parent,
        here.parents[1] / "bin",
        here.parents[2] / "bin",
    ]
    for root in roots:
        for name in names:
            candidate = root / name
            if candidate.exists():
                return str(candidate)
    return ""


def numpy_dtype(data_type: int) -> np.dtype:
    return {
        DT_INT16: np.int16,
        DT_INT24: np.int32,
        DT_FLOAT32: np.float32,
        DT_FLOAT64: np.float64,
        DT_INT64: np.int64,
    }[data_type]
