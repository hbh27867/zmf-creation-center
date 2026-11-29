# -*- coding: utf-8 -*-
from pathlib import Path
import sys
from types import SimpleNamespace
import unittest

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import night_experiment_control as control
import server


class NightHttpGuardTests(unittest.TestCase):
    def handler(self, host, origin=None):
        headers = {"Host": host}
        if origin is not None:
            headers["Origin"] = origin
        handler = SimpleNamespace(
            headers=headers,
            server=SimpleNamespace(server_address=("127.0.0.1", 8191)),
            ALLOWED_ORIGINS=server.Handler.ALLOWED_ORIGINS,
        )
        handler._loopback_request = lambda: server.Handler._loopback_request(handler)
        return handler

    def test_only_actual_loopback_host_is_accepted(self):
        for host in ("127.0.0.1:8191", "localhost:8191", "[::1]:8191"):
            self.assertTrue(server.Handler._loopback_request(self.handler(host)))
        for host in ("attacker.example:8191", "127.0.0.1:8192",
                     "127.0.0.1.evil:8191", "user@127.0.0.1:8191", ""):
            self.assertFalse(server.Handler._loopback_request(self.handler(host)))

    def test_dns_rebinding_origin_is_rejected_despite_matching_host(self):
        handler = self.handler("attacker.example:8191", "http://attacker.example:8191")
        self.assertFalse(server.Handler._loopback_request(handler))
        self.assertIsNone(server.Handler._cors_origin(handler))

    def test_same_origin_loopback_request_is_accepted(self):
        handler = self.handler("127.0.0.1:8191", "http://127.0.0.1:8191")
        self.assertEqual(server.Handler._cors_origin(handler), "http://127.0.0.1:8191")

    def test_control_token_rejects_missing_or_wrong_value(self):
        self.assertTrue(control.authorized(control.CONTROL_TOKEN))
        self.assertFalse(control.authorized(None))
        self.assertFalse(control.authorized("wrong"))


if __name__ == "__main__":
    unittest.main()
