import unittest

from rf4records_fish_map import FISH_MAP


class FishMapTests(unittest.TestCase):
    def test_carp_keys(self):
        self.assertEqual(FISH_MAP["Common Carp"], "carp")
        self.assertEqual(FISH_MAP["Wild Carp"], "common_carp")
