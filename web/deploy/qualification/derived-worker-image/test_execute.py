import json
import sys
import unittest
import subprocess
from unittest.mock import patch
import execute

ARGS = ["execute.py", "--context", "test", "--namespace", "tts-derived-abcd1234", "--schema", "test_" + "a" * 32, "--postgres-image", "postgres@sha256:" + "b" * 64]

class ExecuteTests(unittest.TestCase):
    def fake(self, context, args, data=None):
        self.calls.append((args, data))
        if args[:2] == ["get", "namespace"]:
            return json.dumps({"metadata": {"labels": {"pod-security.kubernetes.io/enforce": "restricted"}}})
        if args[:2] == ["create", "-f"]: return "created"
        if "--ignore-not-found" in args: return ""
        if len(args) >= 4 and args[2] == "get":
            kind = args[3]
            if kind in ("pods", "networkpolicies", "services"): return '{"items": []}'
            if kind == "pvc": return '{"status": {"phase": "Bound"}}'
            if kind == "secret":
                name = args[4]
                keys = {"derived-app": ["postgres-password", "database-url", "test-database-url", "encryption-key", "oidc-client-secret"], "derived-oidc": ["tls.crt", "tls.key"], "derived-mtls": ["token", "server.crt", "client.crt", "client.key"], "derived-fixture": ["source.mp4"]}[name]
                return json.dumps({"data": dict.fromkeys(keys, "")})
            if kind == "pod": return '{"status":{"containerStatuses":[{"name":"runner","state":{"terminated":{"exitCode":0}}}]}}'
        if "logs" in args: return "PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL\nPASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT\nPASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL\n"
        raise AssertionError(args)

    def setUp(self): self.calls = []

    def test_preflight_has_no_mutations(self):
        with patch.object(sys, "argv", ARGS), patch.object(execute, "call", self.fake): execute.main()
        self.assertFalse(any(args[0] == "create" for args, _ in self.calls))

    def test_run_creates_policy_before_pod(self):
        with patch.object(sys, "argv", ARGS + ["--run"]), patch.object(execute, "call", self.fake): execute.main()
        created = [json.loads(data)["kind"] for args, data in self.calls if args[0] == "create"]
        self.assertEqual(created, ["ConfigMap", "NetworkPolicy", "Pod"])

    def test_k3s_arguments_are_not_interpreted_by_a_shell(self):
        with patch.object(sys, "argv", ARGS + ["--kubectl-backend", "k3s"]), patch.object(execute, "call", self.fake): execute.main()
        with patch.object(execute.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, stdout="ok", stderr="")) as run:
            self.assertEqual(execute.call("test", ["get", "pods"]), "ok")
        self.assertEqual(run.call_args.args[0], ["k3s", "kubectl", "--context", "test", "get", "pods"])
        self.assertNotIn("shell", run.call_args.kwargs)

    def test_standalone_backend_remains_available(self):
        with patch.object(sys, "argv", ARGS), patch.object(execute, "call", self.fake): execute.main()
        self.assertEqual(execute.KUBECTL_COMMAND, ("kubectl",))

if __name__ == "__main__": unittest.main()
