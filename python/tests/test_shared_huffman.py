"""Cross-language SHF1 fixture: requires an updated native codec library."""

import os
import struct
import unittest
import zlib

from eegdb_codec import ALGO_SHARED_HUFFMAN, DT_INT16, DT_INT24, EEGDBCodec


@unittest.skipUnless(os.environ.get("EEGDB_CODEC_LIB"), "set EEGDB_CODEC_LIB")
class SharedHuffmanNativeTest(unittest.TestCase):
    def test_explicit_escape_only_tree_fixture(self):
        codec = EEGDBCodec(os.environ["EEGDB_CODEC_LIB"])
        # A leaf containing escape=2147483647, encoded as a signed Go varint.
        # Its zero-bit code means each delta is a 32-bit literal.
        tree = bytes([1, 0xFE, 0xFF, 0xFF, 0xFF, 0x0F])
        body = struct.pack("<iii", 1, 3, -6)  # values: 1, 4, -2
        for bits, data_type in [(16, DT_INT16), (24, DT_INT24)]:
            with self.subTest(bits=bits):
                self.assertTrue(codec.supports(data_type, ALGO_SHARED_HUFFMAN))
                header = struct.pack("<4sB3xIIII", b"SHF1", bits, 3, 3, 1, len(tree))
                directory = struct.pack("<B3xIII", ALGO_SHARED_HUFFMAN, 3, 24 + len(tree) + 16, len(body))
                payload = header + tree + directory + body
                payload += struct.pack("<I", zlib.crc32(payload))
                decoded = codec.decode(data_type, ALGO_SHARED_HUFFMAN, 3, payload)
                self.assertEqual([1, 4, -2], decoded.tolist())


if __name__ == "__main__":
    unittest.main()
