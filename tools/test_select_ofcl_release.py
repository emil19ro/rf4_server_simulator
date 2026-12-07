import unittest

from select_ofcl_release import select


def release(tag, prerelease, created, asset="OFCL-test-windows-amd64.zip", draft=False):
    return {
        "id": created,
        "tag_name": tag,
        "draft": draft,
        "prerelease": prerelease,
        "published_at": f"2026-12-07T{created:06d}Z",
        "assets": [
            {
                "name": asset,
                "url": f"https://api.example/assets/{created}",
                "browser_download_url": f"https://github.example/assets/{created}",
            }
        ],
    }


class SelectOFCLReleaseTest(unittest.TestCase):
    def test_preview_selects_newest_preview(self):
        got = select(
            [
                release("preview-old", True, 100),
                release("preview-new", True, 300),
                release("v1.0.0", False, 400),
            ],
            "preview",
        )
        self.assertEqual(got["release_tag"], "preview-new")

    def test_stable_ignores_preview_and_draft(self):
        got = select(
            [
                release("preview-new", True, 300),
                release("v1.0.1", False, 200),
                release("v1.0.2", False, 400, draft=True),
            ],
            "stable",
        )
        self.assertEqual(got["release_tag"], "v1.0.1")

    def test_requires_one_canonical_asset(self):
        broken = release("preview-new", True, 300)
        broken["assets"] = []
        with self.assertRaisesRegex(ValueError, "no OFCL preview release"):
            select([broken], "preview")


if __name__ == "__main__":
    unittest.main()
