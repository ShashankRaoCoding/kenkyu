import http.client
import unittest
import urllib.error
from unittest.mock import MagicMock, patch

from kenkyu import _launcher


class FetchTests(unittest.TestCase):
    @patch.object(_launcher.time, "sleep")
    @patch.object(_launcher.urllib.request, "urlopen")
    def test_retries_interrupted_response_read(self, urlopen, sleep):
        response = MagicMock()
        response.__enter__.return_value = response
        response.read.side_effect = [
            http.client.IncompleteRead(b"partial"),
            b"complete",
        ]
        urlopen.return_value = response

        self.assertEqual(_launcher._fetch("https://example.test/asset"), b"complete")
        self.assertEqual(urlopen.call_count, 2)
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


if __name__ == "__main__":
    unittest.main()
