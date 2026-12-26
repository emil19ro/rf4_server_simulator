import base64
import json
import random
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest import mock

import stage_rf4hub_compatibility
from stage_rf4hub_compatibility import (
    RF4HUB_FILES,
    _PKCS8_ED25519_PREFIX,
    _SPKI_ED25519_PREFIX,
    _derive_public_key,
    _ed25519_public_from_seed,
    stage,
)


# RFC 8032 §7.1 第一组 Ed25519 测试向量。
RFC8032_SEED = bytes.fromhex(
    "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60"
)
RFC8032_PUBLIC = bytes.fromhex(
    "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"
)
VALID_SPKI_DER = _SPKI_ED25519_PREFIX + RFC8032_PUBLIC
EXPECTED_PUBLIC_B64 = base64.b64encode(RFC8032_PUBLIC).decode("ascii")


def completed_der(der):
    return subprocess.CompletedProcess(
        args=["openssl", "pkey"], returncode=0, stdout=der, stderr=b""
    )


def write_pkcs8_pem(path, seed):
    path.parent.mkdir(parents=True, exist_ok=True)
    der = _PKCS8_ED25519_PREFIX + seed
    body = base64.b64encode(der).decode("ascii")
    lines = [body[i:i + 64] for i in range(0, len(body), 64)]
    path.write_text(
        "-----BEGIN PRIVATE KEY-----\n"
        + "\n".join(lines)
        + "\n-----END PRIVATE KEY-----\n",
        encoding="ascii",
    )


def make_package(path):
    with zipfile.ZipFile(path, "w") as archive:
        for name in RF4HUB_FILES:
            archive.writestr(f"RF4-Hub/compatibility/bin/{name}", b"bin:" + name.encode("ascii"))
        archive.writestr(
            "RF4-Hub/compatibility/rf4hub-compatibility.json",
            json.dumps({"schema": 2, "process_injection": False}),
        )


class DerivePublicKeySpkiTest(unittest.TestCase):
    def derive_with_der(self, der, key_path=Path("join-config.key")):
        with mock.patch(
            "stage_rf4hub_compatibility.subprocess.run",
            return_value=completed_der(der),
        ) as run_mock:
            value = _derive_public_key(key_path)
        run_mock.assert_called_once_with(
            ["openssl", "pkey", "-in", str(key_path), "-pubout", "-outform", "DER"],
            check=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        return value

    def assert_der_rejected(self, der):
        with mock.patch(
            "stage_rf4hub_compatibility.subprocess.run",
            return_value=completed_der(der),
        ):
            with self.assertRaises(ValueError):
                _derive_public_key(Path("join-config.key"))

    def test_valid_ed25519_spki_der_returns_expected_base64(self):
        self.assertEqual(len(VALID_SPKI_DER), 44)
        self.assertEqual(
            RFC8032_PUBLIC,
            _ed25519_public_from_seed(RFC8032_SEED),
        )
        self.assertEqual(self.derive_with_der(VALID_SPKI_DER), EXPECTED_PUBLIC_B64)

    def test_valid_ed25519_stage_output_matches_pure_python_branch(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "hub.zip"
            make_package(package)
            openssl_target = root / "openssl-stage"
            fallback_target = root / "fallback-stage"
            for target in (openssl_target, fallback_target):
                write_pkcs8_pem(target / "certs" / "join-config.key", RFC8032_SEED)

            with mock.patch(
                "stage_rf4hub_compatibility._openssl_available", return_value=True
            ), mock.patch(
                "stage_rf4hub_compatibility.subprocess.run",
                return_value=completed_der(VALID_SPKI_DER),
            ):
                stage(package, openssl_target)

            with mock.patch(
                "stage_rf4hub_compatibility._openssl_available", return_value=False
            ):
                stage(package, fallback_target)

            for relative in (
                "bin/join.json",
                "rf4hub-compatibility.json",
                "certs/join-config.key",
            ):
                self.assertEqual(
                    (openssl_target / relative).read_bytes(),
                    (fallback_target / relative).read_bytes(),
                    relative,
                )
            join = json.loads(
                (openssl_target / "bin" / "join.json").read_text(encoding="utf-8")
            )
            self.assertEqual(join["config_key"], EXPECTED_PUBLIC_B64)
            self.assertEqual(
                join,
                {
                    "config_url": "https://127.0.0.1:443/.well-known/rf4-join.json",
                    "config_key": EXPECTED_PUBLIC_B64,
                    "cert": "server.crt",
                    "region": "CN",
                    "account": "player",
                },
            )

    def test_invalid_existing_key_stops_stage_before_join_json(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "hub.zip"
            make_package(package)
            target = root / "stage"
            key = target / "certs" / "join-config.key"
            key.parent.mkdir(parents=True)
            key.write_bytes(b"existing key")
            with mock.patch.object(
                stage_rf4hub_compatibility, "_openssl_available", return_value=True
            ), mock.patch(
                "stage_rf4hub_compatibility.subprocess.run",
                return_value=completed_der(VALID_SPKI_DER[:-1]),
            ):
                with self.assertRaisesRegex(ValueError, "Ed25519"):
                    stage(package, target)
            self.assertFalse((target / "bin" / "join.json").exists())
            self.assertEqual(key.read_bytes(), b"existing key")

    def test_rejects_truncated_der(self):
        candidates = (
            b"",
            _SPKI_ED25519_PREFIX,
            VALID_SPKI_DER[:31],
            VALID_SPKI_DER[:32],
            VALID_SPKI_DER[:43],
        )
        for der in candidates:
            with self.subTest(length=len(der)):
                self.assert_der_rejected(der)

    def test_rejects_oversized_or_trailing_garbage_der(self):
        candidates = (
            VALID_SPKI_DER + b"\x00",
            VALID_SPKI_DER + b"\x00" * 20,
            _SPKI_ED25519_PREFIX + RFC8032_PUBLIC + bytes(33),
        )
        for der in candidates:
            with self.subTest(length=len(der)):
                self.assert_der_rejected(der)

    def test_rejects_other_algorithm_spki_der(self):
        # P-256 SPKI（91 字节）、RSA 长度量级的 DER、以及长度恰好 44 字节但 OID 非 Ed25519 的 SPKI。
        p256_prefix = bytes.fromhex("3059301306072a8648ce3d020106082a8648ce3d030107034200")
        p256_spki = p256_prefix + b"\x04" + bytes(64)
        x25519_spki = bytes.fromhex("302a300506032b656e032100") + bytes(range(32))
        rsa_sized = bytes.fromhex("30820122300d06092a864886f70d01010105000382010f003082010a02") + bytes(266)
        for label, der in (
            ("p256-spki", p256_spki),
            ("x25519-44-byte-spki", x25519_spki),
            ("rsa-sized-der", rsa_sized),
        ):
            with self.subTest(algorithm=label, length=len(der)):
                self.assert_der_rejected(der)

    def test_rejects_forged_prefix_der(self):
        for index in range(len(_SPKI_ED25519_PREFIX)):
            forged = bytearray(VALID_SPKI_DER)
            forged[index] ^= 0x01
            with self.subTest(prefix_byte=index):
                self.assert_der_rejected(bytes(forged))

        # BIT STRING 未使用比特位非 0 的伪造前缀（长度仍为 44）。
        non_zero_unused_bits = bytearray(VALID_SPKI_DER)
        non_zero_unused_bits[11] = 0x08
        self.assert_der_rejected(bytes(non_zero_unused_bits))

    def test_rejects_random_and_all_zero_der(self):
        rng = random.Random(20261226)
        candidates = [bytes(44), b"\xff" * 44]
        for length in (7, 32, 43, 44, 45, 128):
            blob = bytearray(rng.randbytes(length))
            if length >= len(_SPKI_ED25519_PREFIX):
                blob[:len(_SPKI_ED25519_PREFIX)] = b"\x00" * len(_SPKI_ED25519_PREFIX)
            candidates.append(bytes(blob))
        for der in candidates:
            with self.subTest(length=len(der)):
                self.assert_der_rejected(der)


if __name__ == "__main__":
    unittest.main()
