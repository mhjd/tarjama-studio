import json
import base64
import hashlib
import sys
import unittest
from unittest.mock import patch
import execute
import manifest
import migration_preflight_manifest

ARGS = ["execute.py", "--context", "isolated", "--namespace", "tts-long-abcd1234"]

class ExecuteTests(unittest.TestCase):
    def setUp(self): self.calls = []; self.running = False; self.recreate = False; self.tamper = False; self.old_image = False; self.env_case = None; self.bad_config = False; self.existing = False; self.alias = False; self.db_check = False; self.migration_result = "1"; self.db_tamper = False
    def fake(self, args, input=None, capture=True, **kwargs):
        self.calls.append((args, input))
        if args[:2] == ["get", "namespace"]: return json.dumps({"metadata":{"labels":{"pod-security.kubernetes.io/enforce":"restricted"}}})
        if args[:2] == ["create", "-f"]: return "created"
        if "--ignore-not-found" in args: return ""
        if len(args) >= 4 and args[2] == "get":
            kind = args[3]
            if kind in ("pods", "services", "networkpolicies"):
                names = ({"pods":["long-sirat"], "services":[], "networkpolicies":["long-sirat-only"]}[kind] if self.running else ({"pods":[], "services":[], "networkpolicies":["long-sirat-only"]}[kind] if self.recreate else []))
                if self.db_check and kind == "pods": names = ["long-db-preflight"]
                if self.db_check and kind == "networkpolicies": names = ["long-db-preflight-only"]
                return json.dumps({"items":[{"metadata":{"name":name}} for name in names]})
            if kind == "pvc": return '{"status":{"phase":"Bound","capacity":{"storage":"16Gi"}}}'
            if kind == "secret":
                keys = {"long-app": ["postgres-password","database-url","encryption-key","oidc-client-secret"], "long-oidc":["tls.crt","tls.key"], "long-mtls":["token","server.crt","client.crt","client.key"], "long-media-token":["token"], "long-pin-receipt":["receipt.json"], "long-job-pin-receipt":["receipt.json"], "long-fixture":["fixture.sql","identity.json","cookie.txt","csrf.txt"], "long-resume-session":["cookie.txt","csrf.txt"]}[args[4]]
                return json.dumps({"immutable": True, "data": dict.fromkeys(keys, "")})
            if kind == "pod":
                if self.db_check and args[4] == "long-db-preflight":
                    spec = migration_preflight_manifest.render("tts-long-abcd1234")["items"][1]["spec"]
                    postgres = next(c for c in spec["containers"] if c["name"] == "postgres")
                    volumes = [v for v in spec["volumes"] if v["name"] in ("db", "pgsocket", "tmp")]
                    if self.db_tamper: volumes[0]["persistentVolumeClaim"]["claimName"] = "other"
                    return json.dumps({"metadata":{"name":"long-db-preflight"},"spec":{"securityContext":spec["securityContext"],"containers":[postgres],"volumes":volumes},"status":{"containerStatuses":[{"name":"postgres","state":{"running":{ "startedAt":"2026-11-06T00:00:00Z"}}}]}})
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
                    entry = {"name":name,"state":{"terminated":{"exitCode":0}}}
                    if name == "migrate": entry["imageID"] = manifest.WEB
                    statuses.append(entry)
                if self.alias:
                    for entry in statuses:
                        if entry["name"] in ("web", "migrate"):
                            entry["imageID"] = "docker.io/library/import@sha256:" + "c" * 64
                            entry["containerID"] = "containerd://" + "a" * 64
                pod["status"] = {"containerStatuses":statuses}
                return json.dumps(pod)
            if kind == "configmap": return json.dumps(manifest.render("tts-long-abcd1234")["items"][0])
            if kind == "networkpolicy":
                if self.db_check and args[4] == "long-db-preflight-only": return json.dumps({"spec":{"podSelector":{},"policyTypes":["Ingress","Egress"],"ingress":[],"egress":[]}})
                return json.dumps(manifest.render("tts-long-abcd1234")["items"][1])
        if "exec" in args: return self.migration_result if self.db_check and "long-db-preflight" in args else ""
        raise AssertionError(args)

    def test_prepare_existing_has_read_only_seed_and_run_passes_mode(self):
        from subprocess import CompletedProcess
        def run_subprocess(cmd, **kwargs):
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c" if cmd[3] == manifest.WEB else "8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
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

    def test_runtime_alias_requires_image_and_container_proofs(self):
        import copy
        reference = manifest.WEB
        config = "sha256:" + "b" * 64
        alias = "docker.io/library/import-2026-11-07@sha256:" + "c" * 64
        container_id = "a" * 64
        entry = {"imageID": alias, "containerID": "containerd://" + container_id}
        image_status = {"id": config, "repoDigests": [reference, alias]}
        inspection = {"status": {"id": container_id}, "info": {"config": {"image": {"image": config, "user_specified_image": reference}}}}
        def check(e, s, i):
            execute.verify_runtime_image(e, reference, config, s, lambda cid: i)
        check(entry, image_status, inspection)
        for case in ("alias", "config", "container", "container_id", "actual_config", "requested"):
            e, s, i = copy.deepcopy((entry, image_status, inspection))
            if case == "alias": s["repoDigests"] = [reference]
            if case == "config": s["id"] = "sha256:" + "d" * 64
            if case == "container": e.pop("containerID")
            if case == "container_id": i["status"]["id"] = "d" * 64
            if case == "actual_config": i["info"]["config"]["image"]["image"] = "sha256:" + "d" * 64
            if case == "requested": i["info"]["config"]["image"]["user_specified_image"] = "wrong"
            with self.subTest(case=case), self.assertRaises(RuntimeError): check(e, s, i)

    def test_run_inspects_alias_for_web_and_migrate(self):
        from subprocess import CompletedProcess
        alias = "docker.io/library/import@sha256:" + "c" * 64
        web_config = "sha256:c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c"
        worker_config = "sha256:8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
        inspections = []
        def subprocess_mock(cmd, **kwargs):
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                config = web_config if cmd[3] == manifest.WEB else worker_config
                return CompletedProcess(cmd, 0, json.dumps({"status":{"id":config,"repoDigests":[cmd[3],alias]}}), "")
            if cmd[:3] == ["k3s", "crictl", "inspect"]:
                inspections.append(cmd[3])
                return CompletedProcess(cmd, 0, json.dumps({"status":{"id":cmd[3]},"info":{"config":{"image":{"image":web_config,"user_specified_image":manifest.WEB}}}}), "")
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, self.fake(cmd[i+2:], kwargs.get("input")), "")
        self.running = True; self.alias = True
        with patch.object(sys, "argv", ARGS+["--action", "verify-existing"]), patch.object(execute.subprocess, "run", side_effect=subprocess_mock), patch.object(execute, "validate_secret_values"):
            execute.main()
        self.assertEqual(inspections, ["a" * 64, "a" * 64])
        self.assertFalse(any("/code/launch.py" in args for args, _ in self.calls))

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
                sha = "c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c" if cmd[3] == manifest.WEB else "8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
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

    def test_memory_preflight_requires_live_copy_migrations(self):
        from subprocess import CompletedProcess
        def run_subprocess(cmd, **kwargs):
            i = cmd.index("--context")
            return CompletedProcess(cmd, 0, stdout=self.fake(cmd[i+2:], kwargs.get("input")), stderr="")
        args = ARGS+["--action", "preflight", "--resume-existing-job", "--resume-memory-78", "--migration-db-pod", "long-db-preflight"]
        with patch.object(sys, "argv", args[:-2]), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaises(SystemExit): execute.main()
        self.assertFalse(self.calls)
        self.db_check = True
        with patch.object(sys, "argv", args), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            execute.main()
        checks = [a for a,_ in self.calls if "exec" in a]
        self.assertEqual(len(checks), 1)
        command = checks[0][-1]
        self.assertIn("default_transaction_read_only=on", command)
        for migration in ("019_dubbing_memory_retries.sql", "020_dubbing_memory_wait.sql", "021_dubbing_capacity_wait.sql"):
            self.assertIn(migration, command)
        for missing in ("019", "020", "021"):
            self.migration_result = "0"
            with self.subTest(missing=missing), patch.object(sys, "argv", args), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
                with self.assertRaisesRegex(RuntimeError, "migrations 019, 020 and 021"):
                    execute.main()
        self.migration_result = "1"; self.db_tamper = True
        with patch.object(sys, "argv", args), patch.object(execute.subprocess, "run", side_effect=run_subprocess), patch.object(execute, "validate_secret_values"):
            with self.assertRaisesRegex(RuntimeError, "volume differs"):
                execute.main()

    def test_run_requires_window_and_rejects_changed_volume(self):
        def run_subprocess(cmd, **kwargs):
            from subprocess import CompletedProcess
            if cmd[:3] == ["k3s", "crictl", "inspecti"]:
                sha = "c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c" if cmd[3] == manifest.WEB else "8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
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
                sha = "c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c" if cmd[3] == manifest.WEB else "8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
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
                sha = "c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c" if cmd[3] == manifest.WEB else "8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9"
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
