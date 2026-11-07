import json
import base64
import hashlib
import sys
import unittest
from unittest.mock import patch
import execute
import manifest

ARGS = ["execute.py", "--context", "isolated", "--namespace", "tts-long-abcd1234"]

class ExecuteTests(unittest.TestCase):
    def setUp(self): self.calls = []; self.running = False; self.recreate = False; self.tamper = False; self.old_image = False; self.env_case = None; self.bad_config = False; self.existing = False
    def fake(self, args, input=None, capture=True, **kwargs):
        self.calls.append((args, input))
        if args[:2] == ["get", "namespace"]: return json.dumps({"metadata":{"labels":{"pod-security.kubernetes.io/enforce":"restricted"}}})
        if args[:2] == ["create", "-f"]: return "created"
        if "--ignore-not-found" in args: return ""
        if len(args) >= 4 and args[2] == "get":
            kind = args[3]
            if kind in ("pods", "services", "networkpolicies"):
                names = ({"pods":["long-sirat"], "services":[], "networkpolicies":["long-sirat-only"]}[kind] if self.running else ({"pods":[], "services":[], "networkpolicies":["long-sirat-only"]}[kind] if self.recreate else []))
                return json.dumps({"items":[{"metadata":{"name":name}} for name in names]})
            if kind == "pvc": return '{"status":{"phase":"Bound","capacity":{"storage":"16Gi"}}}'
            if kind == "secret":
                keys = {"long-app": ["postgres-password","database-url","encryption-key","oidc-client-secret"], "long-oidc":["tls.crt","tls.key"], "long-mtls":["token","server.crt","client.crt","client.key"], "long-media-token":["token"], "long-pin-receipt":["receipt.json"], "long-job-pin-receipt":["receipt.json"], "long-fixture":["fixture.sql","identity.json","cookie.txt","csrf.txt"], "long-resume-session":["cookie.txt","csrf.txt"]}[args[4]]
                return json.dumps({"immutable": True, "data": dict.fromkeys(keys, "")})
            if kind == "pod":
                pod = manifest.render("tts-long-abcd1234", resume_existing=self.existing)["items"][2]
                containers = {c["name"]: c for c in pod["spec"]["containers"]}
                if self.env_case == "omitted_empty": containers["issuer"].pop("env")
                if self.env_case == "unexpected": containers["issuer"]["env"] = [{"name":"UNEXPECTED","value":"1"}]
                if self.env_case == "missing_required": containers["web"].pop("env")
                if self.tamper: pod["spec"]["volumes"][7]["persistentVolumeClaim"]["claimName"] = "other"
                statuses = []
                for name, sha in (("web", manifest.WEB), ("worker", manifest.WORKER), ("dubbing-worker", manifest.WORKER)):
                    if self.old_image and name == "dubbing-worker": sha = "15007aa8ad7d14eb8b85c1eef11e3aacae3bc4451d207c7a1c107b16f76d3629"
                    statuses.append({"name":name,"state":{"running":{"startedAt":"2026-11-06T00:00:00Z"}},"imageID":sha})
                for name in ("postgres", "issuer", "media", "runner"):
                    statuses.append({"name":name,"state":{"running":{"startedAt":"2026-11-06T00:00:00Z"}}})
                for name in ("seed", "migrate"):
                    statuses.append({"name":name,"state":{"terminated":{"exitCode":0}}})
                pod["status"] = {"containerStatuses":statuses}
                return json.dumps(pod)
            if kind == "configmap": return json.dumps(manifest.render("tts-long-abcd1234")["items"][0])
            if kind == "networkpolicy": return json.dumps(manifest.render("tts-long-abcd1234")["items"][1])
        if "exec" in args: return ""
        raise AssertionError(args)

    def test_prepare_existing_has_read_only_seed_and_run_passes_mode(self):
        from subprocess import CompletedProcess
        def run_subprocess(cmd, **kwargs):
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59" if cmd[3] == manifest.WEB else "c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a"
                return CompletedProcess(cmd, 0, stdout=json.dumps({"status":{"id":"sha256:"+sha}}), stderr="")
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, stdout=self.fake(cmd[i+2:], kwargs.get("input")), stderr="")
        self.existing = True
        with patch.object(sys, "argv", ARGS+["--action", "prepare-existing", "--resume-existing-job"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            execute.main()
        created = [json.loads(data) for args, data in self.calls if args[0] == "create"]
        self.assertEqual([item["kind"] for item in created], ["ConfigMap", "NetworkPolicy", "Pod"])
        seed = next(c for c in created[-1]["spec"]["containers"] if c["name"] == "seed")
        self.assertEqual(seed["command"], ["/bin/sh", "/code/resume_seed.sh"])
        self.calls.clear(); self.running = True
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window", "--resume-existing-job"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            execute.main()
        launch = [args for args, _ in self.calls if "/code/launch.py" in args]
        self.assertEqual(len(launch), 1)
        self.assertIn("--resume-existing-job", launch[0])

    def test_capacity_units(self):
        self.assertEqual(execute.quantity_bytes("4Gi"), 4*1024**3)
        with self.assertRaises(ValueError): execute.quantity_bytes("invalid")

    def test_secret_consistency_and_no_token_in_sql(self):
        enc = lambda data: base64.b64encode(data).decode()
        token, csrf = "a"*64, "b"*32
        sql = (hashlib.sha256(token.encode()).hexdigest()+csrf).encode(); identity = b"synthetic"
        receipt = {"id":"a"*32,"owner":execute.boot.OWNER,"project":execute.boot.PROJECT,"media":execute.boot.MEDIA,"generation":1,"size":execute.boot.SIZE,"sha256":execute.boot.SHA,"stage":"committed"}
        values = {"long-fixture":{"fixture.sql":enc(sql),"identity.json":enc(identity),"cookie.txt":enc(("tarjama_session="+token).encode()),"csrf.txt":enc(csrf.encode())},"long-pin-receipt":{"receipt.json":enc(json.dumps(receipt).encode())},"long-media-token":{"token":enc(b"x"*32)},"long-app":{"database-url":enc(("postgres://qualification:pw@127.0.0.1/qualification?search_path="+manifest.SCHEMA).encode()),"postgres-password":enc(b"pw"),"encryption-key":enc(base64.b64encode(b"x"*32)),"oidc-client-secret":enc(b"synthetic")}}
        with patch.object(manifest, "SQL_SHA", hashlib.sha256(sql).hexdigest()), patch.object(manifest, "IDENTITY_SHA", hashlib.sha256(identity).hexdigest()):
            execute.validate_secret_values(values)
            values["long-resume-session"] = {"cookie.txt":enc(("tarjama_session="+"d"*64).encode()), "csrf.txt":enc(("e"*32).encode())}
            historical = dict(receipt, stage="retired")
            job_pin = dict(receipt, id="b"*32)
            values["long-pin-receipt"]["receipt.json"] = enc(json.dumps(historical).encode())
            values["long-job-pin-receipt"] = {"receipt.json":enc(json.dumps(job_pin).encode())}
            execute.validate_secret_values(values, resume_existing=True)
            values["long-job-pin-receipt"]["receipt.json"] = enc(json.dumps(dict(job_pin, id=historical["id"])).encode())
            with self.assertRaises(ValueError): execute.validate_secret_values(values, resume_existing=True)
            values["long-job-pin-receipt"]["receipt.json"] = enc(json.dumps(job_pin).encode())
            values["long-resume-session"]["cookie.txt"] = values["long-fixture"]["cookie.txt"]
            with self.assertRaises(ValueError): execute.validate_secret_values(values, resume_existing=True)
            values["long-resume-session"]["cookie.txt"] = enc(("tarjama_session="+"d"*64).encode())
            values["long-fixture"]["csrf.txt"] = enc(b"c"*32)
            with self.assertRaises(ValueError): execute.validate_secret_values(values, resume_existing=True)

    def test_preflight_is_read_only_and_create_does_not_launch(self):
        def run_subprocess(cmd, **kwargs):
            from subprocess import CompletedProcess
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59" if cmd[3] == manifest.WEB else "c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a"
                if self.bad_config: sha = "a" * 64
                return CompletedProcess(cmd, 0, stdout=json.dumps({"status":{"id":"sha256:"+sha}}), stderr="")
            context_pos = cmd.index("--context")
            args = cmd[context_pos+2:]
            return CompletedProcess(cmd, 0, stdout=self.fake(args, kwargs.get("input")), stderr="")
        with patch.object(sys, "argv", ARGS), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        self.assertFalse(any(args[0] == "create" for args, _ in self.calls))
        self.calls.clear()
        with patch.object(sys, "argv", ARGS+["--action", "create"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        kinds = [json.loads(data)["kind"] for args,data in self.calls if args[0] == "create"]
        self.assertEqual(kinds, ["ConfigMap", "NetworkPolicy", "Pod"])
        self.assertFalse(any("exec" in args for args, _ in self.calls))

    def test_run_requires_window_and_rejects_changed_volume(self):
        def run_subprocess(cmd, **kwargs):
            from subprocess import CompletedProcess
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59" if cmd[3] == manifest.WEB else "c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a"
                if self.bad_config: sha = "a" * 64
                return CompletedProcess(cmd, 0, stdout=json.dumps({"status":{"id":"sha256:"+sha}}), stderr="")
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, stdout=self.fake(cmd[i+2:], kwargs.get("input")), stderr="")
        self.running = True
        with patch.object(sys, "argv", ARGS+["--action", "run"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaises(RuntimeError): execute.main()
        self.assertFalse(any("exec" in args for args, _ in self.calls))
        self.calls.clear(); self.tamper = True
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaises(RuntimeError): execute.main()
        self.assertFalse(any("exec" in args for args, _ in self.calls))
        self.calls.clear(); self.tamper = False; self.old_image = True
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaisesRegex(RuntimeError, "runtime identity"): execute.main()
        self.assertFalse(any("exec" in args for args, _ in self.calls))
        self.old_image = False
        self.calls.clear(); self.bad_config = True
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaisesRegex(RuntimeError, "configuration mismatch"): execute.main()
        self.assertFalse(any("exec" in args for args, _ in self.calls))
        self.bad_config = False
        self.calls.clear(); self.tamper = False
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        self.assertEqual(sum("exec" in args for args, _ in self.calls), 2)
        self.calls.clear()
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window", "--resume"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        launch_calls = [args for args, _ in self.calls if "/code/launch.py" in args]
        self.assertEqual(len(launch_calls), 1)
        self.assertIn("--resume", launch_calls[0])
        self.calls.clear()
        with patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window", "--resume", "--resume-recovered"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        launch_calls = [args for args, _ in self.calls if "/code/launch.py" in args]
        self.assertEqual(len(launch_calls), 1)
        self.assertIn("--resume-recovered", launch_calls[0])

    def test_recreate_creates_only_pod_and_preserves_resources(self):
        def run_subprocess(cmd, **kwargs):
            from subprocess import CompletedProcess
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59" if cmd[3] == manifest.WEB else "c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a"
                if self.bad_config: sha = "a" * 64
                return CompletedProcess(cmd, 0, stdout=json.dumps({"status":{"id":"sha256:"+sha}}), stderr="")
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, stdout=self.fake(cmd[i+2:], kwargs.get("input")), stderr="")
        self.recreate = True
        with patch.object(sys, "argv", ARGS+["--action", "recreate"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"): execute.main()
        self.assertEqual([json.loads(data)["kind"] for args, data in self.calls if args[0] == "create"], ["Pod"])
        self.assertFalse(any("delete" in args or "exec" in args for args, _ in self.calls))

    def test_kubernetes_omitted_empty_env_only(self):
        def run_subprocess(cmd, **kwargs):
            from subprocess import CompletedProcess
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59" if cmd[3] == manifest.WEB else "c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a"
                if self.bad_config: sha = "a" * 64
                return CompletedProcess(cmd, 0, stdout=json.dumps({"status":{"id":"sha256:"+sha}}), stderr="")
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, stdout=self.fake(cmd[i+2:], kwargs.get("input")), stderr="")
        self.running = True
        for case in ("omitted_empty", "unexpected", "missing_required"):
            self.calls.clear(); self.env_case = case
            with self.subTest(case=case), patch.object(sys, "argv", ARGS+["--action", "run", "--confirmed-window"]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
                if case == "omitted_empty":
                    execute.main()
                    self.assertEqual(sum("exec" in args for args, _ in self.calls), 2)
                else:
                    with self.assertRaisesRegex(RuntimeError, "/env"): execute.main()
                    self.assertFalse(any("exec" in args for args, _ in self.calls))

if __name__ == "__main__": unittest.main()
