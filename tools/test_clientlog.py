"""tools/clientlog.ps1 -Since regression: blocks are filtered by time, not by string.

Run from tools/:  python -B -m unittest -v test_clientlog

Log dates are built from the current local date so the clock-time form of
-Since ('HH:mm' = today at that time, yesterday if it is later than now) stays
stable.
"""

import datetime as dt
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

TOOLS = Path(__file__).resolve().parent
SCRIPT = TOOLS / 'clientlog.ps1'
LAST = 50
TIME_FMT = '%Y.%m.%d %H:%M:%S'


def stamp(t):
    return t.strftime(TIME_FMT)


def at(day, hour, minute=0, second=0):
    return dt.datetime.combine(day, dt.time(hour, minute, second))


def write_log(path, times):
    lines = []
    for i, t in enumerate(times):
        lines.append(f'{stamp(t)}.1234+03:00 System.InvalidCastException: boom {i}')
        lines.append('   at Player.Rig()')
    Path(path).write_text('\n'.join(lines) + '\n', encoding='utf-8')


def run_clientlog(path, since=None, shell='pwsh'):
    cmd = [shell, '-NoProfile', '-File', str(SCRIPT), '-Path', str(path), '-Last', str(LAST)]
    if since is not None:
        cmd += ['-Since', since]
    return subprocess.run(cmd, capture_output=True, text=True, errors='replace', timeout=120)


def summary(proc):
    """Return (total, shown) parsed from the 'exceptions: N  (showing last M)' line."""
    out = proc.stdout + proc.stderr
    m = re.search(r'exceptions: (\d+)\s+\(showing last (\d+)\)', out)
    if not m:
        raise AssertionError(f'no summary line in output:\n{out}')
    return int(m.group(1)), int(m.group(2))


def clock_since(now):
    """A clock time that is surely 'today' for the script: an hour ago, floored.

    Right after midnight that would land on yesterday and the script would read
    it as yesterday, so fall back to the current minute (still <= now).
    """
    t = (now - dt.timedelta(hours=1)).replace(second=0, microsecond=0)
    if t.date() != now.date():
        t = now.replace(second=0, microsecond=0)
    return t


class ClientLogSince(unittest.TestCase):
    def setUp(self):
        if shutil.which('pwsh') is None:
            self.fail('pwsh not found on PATH: clientlog.ps1 cannot be exercised')
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.log = Path(self.tmp.name) / 'Player.log'

    def check(self, since, times, kept):
        write_log(self.log, times)
        proc = run_clientlog(self.log, since)
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        total, shown = summary(proc)
        self.assertEqual((total, shown), (kept, min(kept, LAST)),
                         f'unexpected count for -Since {since!r}\n{proc.stdout}')

    def test_clock_time_keeps_only_todays_blocks_after_it(self):
        now = dt.datetime.now()
        since = clock_since(now)
        today = since.date()
        yesterday = today - dt.timedelta(days=1)
        second = dt.timedelta(seconds=1)
        minute = dt.timedelta(minutes=1)
        times = [
            at(yesterday, since.hour, since.minute) + 2 * minute,  # later clock, earlier day
            at(yesterday, 23, 59),
            since - 2 * minute,  # earlier today
            since - minute,
            since + second,
            since + minute,
            since + 2 * minute,
            since + 3 * second,
        ]
        # '2024.12.24 23:59:10' -ge '12:01' is True under string comparison, so
        # the old script kept every yesterday block; only the 4 later-today blocks may stay.
        self.check(since.strftime('%H:%M'), times, 4)

    def test_clock_time_with_seconds(self):
        now = dt.datetime.now()
        since = clock_since(now)
        yesterday = since.date() - dt.timedelta(days=1)
        second = dt.timedelta(seconds=1)
        times = [
            at(yesterday, since.hour, since.minute) + 5 * second,
            since - second,
            since,
            since + 30 * second,
            since + 60 * second,
        ]
        self.check(since.strftime('%H:%M:%S'), times, 3)

    def test_full_timestamp_compares_the_whole_time(self):
        now = dt.datetime.now()
        today = now.date()
        yesterday = today - dt.timedelta(days=1)
        boundary = dt.datetime.combine(today, dt.time(12, 1, 0))
        second = dt.timedelta(seconds=1)
        times = [
            at(yesterday, 23, 59),  # later clock, earlier day
            boundary - second,
            boundary,
            boundary + second,
            boundary + 2 * second,
        ]
        self.check(stamp(boundary), times, 3)

    def test_single_line_at_since_boundary(self):
        timestamp = '2026.12.25 12:01:00'
        self.log.write_text(
            timestamp + '.1234+03:00 System.InvalidCastException: boom\n',
            encoding='utf-8',
        )
        shells = ['pwsh']
        if shutil.which('powershell.exe'):
            shells.append('powershell.exe')
        for shell in shells:
            with self.subTest(shell=shell):
                proc = run_clientlog(self.log, timestamp, shell)
                self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                self.assertEqual(summary(proc), (1, 1))

    def test_no_since_keeps_every_block(self):
        today = dt.datetime.now().date()
        times = [
            at(today - dt.timedelta(days=2), 23, 59, 59),
            at(today - dt.timedelta(days=1), 1, 0),
            at(today, 0, 0, 1),
            at(today, 12, 30),
        ]
        self.check(None, times, 4)

    def test_invalid_since_is_an_error(self):
        write_log(self.log, [dt.datetime.now().replace(microsecond=0)])
        for bad in ('25:61', '2026.12.25', '2026-12-25 12:01', 'noon'):
            with self.subTest(since=bad):
                proc = run_clientlog(self.log, bad)
                self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                self.assertIn('-Since', proc.stderr + proc.stdout)


if __name__ == '__main__':
    unittest.main()
