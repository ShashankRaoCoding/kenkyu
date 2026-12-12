import http.client
import unittest
import urllib.error
from unittest.mock import MagicMock, patch

from kensen import _launcher


class FetchTests(unittest.TestCase):
    @patch.object(_launcher, "tqdm")
    @patch.object(_launcher.urllib.request, "urlopen")
    def test_downloads_in_chunks(self, urlopen, tqdm_mock):
        response = MagicMock()
        response.__enter__.return_value = response
        response.headers.get.return_value = "6"
        response.read.side_effect = [b"abc", b"def", b""]
        urlopen.return_value = response
        progress = tqdm_mock.return_value.__enter__.return_value

        self.assertEqual(_launcher._fetch("https://example.test/asset"), b"abcdef")

        self.assertEqual(response.read.call_count, 3)
        for call in response.read.call_args_list:
            self.assertEqual(call.args, (_launcher._DOWNLOAD_CHUNK_SIZE,))
        self.assertEqual(progress.update.call_count, 2)

    @patch.object(_launcher.time, "sleep")
    @patch.object(_launcher.urllib.request, "urlopen")
    def test_retries_interrupted_response_read(self, urlopen, sleep):
        interrupted = MagicMock()
        interrupted.__enter__.return_value = interrupted
        interrupted.status = 206
        interrupted.headers.get.return_value = None
        interrupted.read.side_effect = http.client.IncompleteRead(b"partial")

        resumed = MagicMock()
        resumed.__enter__.return_value = resumed
        resumed.status = 206
        resumed.headers.get.side_effect = (
            lambda name: "8" if name == "Content-Length" else None
        )
        resumed.read.side_effect = [b"complete", b""]
        urlopen.side_effect = [interrupted, resumed]

        self.assertEqual(_launcher._fetch("https://example.test/asset"), b"partialcomplete")
        self.assertEqual(urlopen.call_count, 2)
        range_header = urlopen.call_args_list[1].args[0].headers["Range"]
        self.assertEqual(range_header, "bytes=7-")
        sleep.assert_called_once_with(1)

    @patch.object(_launcher.time, "sleep")
    @patch.object(_launcher.urllib.request, "urlopen")
    def test_retries_when_response_ends_before_content_length(self, urlopen, sleep):
        interrupted = MagicMock()
        interrupted.__enter__.return_value = interrupted
        interrupted.status = 200
        interrupted.headers.get.side_effect = (
            lambda name: "10" if name == "Content-Length" else None
        )
        interrupted.read.side_effect = [b"partial", b""]

        resumed = MagicMock()
        resumed.__enter__.return_value = resumed
        resumed.status = 206
        resumed.headers.get.side_effect = (
            lambda name: "3" if name == "Content-Length" else None
        )
        resumed.read.side_effect = [b"xyz", b""]
        urlopen.side_effect = [interrupted, resumed]

        self.assertEqual(_launcher._fetch("https://example.test/asset"), b"partialxyz")
        self.assertEqual(urlopen.call_count, 2)
        range_header = urlopen.call_args_list[1].args[0].headers["Range"]
        self.assertEqual(range_header, "bytes=7-")
        sleep.assert_called_once_with(1)

    @patch.object(_launcher.time, "sleep")
    @patch.object(_launcher.urllib.request, "urlopen")
    def test_does_not_retry_not_found(self, urlopen, sleep):
        urlopen.side_effect = urllib.error.HTTPError(
            "https://example.test/asset", 404, "Not Found", {}, None
        )

        with self.assertRaises(urllib.error.HTTPError):
            _launcher._fetch("https://example.test/asset")

        urlopen.assert_called_once()
        sleep.assert_not_called()

    @patch.object(_launcher.urllib.request, "urlopen")
    def test_ignores_response_when_server_does_not_support_range(self, urlopen):
        interrupted = MagicMock()
        interrupted.__enter__.return_value = interrupted
        interrupted.status = 200
        interrupted.headers.get.return_value = None
        interrupted.read.side_effect = http.client.IncompleteRead(b"old")

        full = MagicMock()
        full.__enter__.return_value = full
        full.status = 200
        full.headers.get.return_value = None
        full.read.side_effect = [b"new", b""]
        urlopen.side_effect = [interrupted, full]

        self.assertEqual(_launcher._fetch("https://example.test/asset"), b"new")


class InterpreterFlagTests(unittest.TestCase):
    def test_splits_the_flag_out(self):
        self.assertEqual(
            _launcher.split_interpreter(["--interpreter", "/v/bin/python", "--open", "x"]),
            ("/v/bin/python", ["--open", "x"]),
        )
        self.assertEqual(
            _launcher.split_interpreter(["--db", "a.db", "--interpreter=/p"]),
            ("/p", ["--db", "a.db"]),
        )

    def test_no_flag_leaves_args_alone(self):
        self.assertEqual(_launcher.split_interpreter(["--open"]), (None, ["--open"]))
        self.assertEqual(_launcher.split_interpreter([]), (None, []))

    def test_after_double_dash_is_positional(self):
        self.assertEqual(
            _launcher.split_interpreter(["--", "--interpreter", "x"]),
            (None, ["--", "--interpreter", "x"]),
        )

    def test_child_env_puts_the_interpreter_folder_first_on_path(self):
        env = _launcher.child_env("/d/venv/bin/python", {"PATH": "/usr/bin"})
        self.assertEqual(env["KENSEN_PYTHON"], "/d/venv/bin/python")
        self.assertEqual(env["PATH"].split(_launcher.os.pathsep)[0], "/d/venv/bin")
        self.assertTrue(env["PATH"].endswith("/usr/bin"))

    def test_child_env_without_interpreter_is_unchanged(self):
        self.assertEqual(_launcher.child_env(None, {"PATH": "/usr/bin"}), {"PATH": "/usr/bin"})


class NamingTests(unittest.TestCase):
    def test_asset_name_and_home(self):
        with patch.object(_launcher, "TAG", "v1.2.3"):
            self.assertTrue(_launcher.asset_name().startswith("kensen_v1.2.3_"))
        with patch.dict(_launcher.os.environ, {"KENSEN_HOME": "/h", "KENSEN_HOME": "/h"}):
            self.assertEqual(str(_launcher.bin_dir()), "/h/bin".replace("/", _launcher.os.sep))


if __name__ == "__main__":
    unittest.main()
