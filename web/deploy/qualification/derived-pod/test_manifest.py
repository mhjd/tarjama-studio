import unittest
import manifest

NS = "tts-derived-abcd1234"
SCHEMA = "test_" + "a" * 32
PG = "docker.io/library/postgres@sha256:" + "b" * 64

class ManifestTests(unittest.TestCase):
    def test_pod_is_restricted_and_network_is_bounded(self):
        obj = manifest.render(NS, SCHEMA, PG)
        config, policy, pod = obj["items"]
        self.assertEqual(policy["spec"]["egress"][0]["to"][0]["ipBlock"]["cidr"], "10.42.0.1/32")
        self.assertEqual(policy["spec"]["ingress"], [])
        self.assertFalse(pod["spec"]["automountServiceAccountToken"])
        for c in pod["spec"]["containers"]:
            self.assertEqual(c["securityContext"]["capabilities"]["drop"], ["ALL"])
            self.assertTrue(c["securityContext"]["readOnlyRootFilesystem"])
            self.assertEqual(c["imagePullPolicy"], "Never")
        self.assertIn("runner.py", config["data"])
        self.assertEqual(pod["spec"]["containers"][2]["image"], manifest.WEB)

    def test_rejects_production_or_unpinned_inputs(self):
        for ns, schema, pg in [("atelier", SCHEMA, PG), (NS, "public", PG), (NS, SCHEMA, "postgres:latest")]:
            with self.assertRaises(ValueError): manifest.render(ns, schema, pg)

    def test_delivery_and_secrets_read_only(self):
        pod = manifest.render(NS, SCHEMA, PG)["items"][2]
        for c in pod["spec"]["containers"]:
            for m in c["volumeMounts"]:
                if m["name"] in {"delivery", "app", "mtls", "fixture", "oidc"}:
                    self.assertTrue(m["readOnly"])

    def test_postgres_socket_has_writable_directory(self):
        pod = manifest.render(NS, SCHEMA, PG)["items"][2]
        pg = next(c for c in pod["spec"]["containers"] if c["name"] == "postgres")
        self.assertFalse(any(arg.startswith("unix_socket_directories=") for arg in pg["command"]))
        self.assertTrue(pg["securityContext"]["readOnlyRootFilesystem"])
        self.assertTrue(any(m["name"] == "pgsocket" and m["mountPath"] == "/var/run/postgresql" and not m["readOnly"] for m in pg["volumeMounts"]))
        self.assertTrue(any(v["name"] == "pgsocket" and "emptyDir" in v for v in pod["spec"]["volumes"]))

if __name__ == "__main__": unittest.main()
