import copy
import unittest
import execute
import migration_preflight_manifest as candidate


class MigrationPreflightManifestTests(unittest.TestCase):
    def test_only_private_postgres_with_denied_network_and_expected_pvc(self):
        objects=candidate.render("tts-long-abcd1234")["items"]
        self.assertEqual([o["kind"] for o in objects],["NetworkPolicy","Pod"])
        pod=objects[1]
        volumes={v["name"] for v in pod["spec"]["volumes"]}
        mounts=[m["name"] for c in pod["spec"]["containers"] for m in c["volumeMounts"]]
        self.assertEqual(set(mounts), volumes)
        self.assertEqual(len(mounts),len(volumes))
        pod["status"]={"containerStatuses":[{"name":"postgres","state":{"running":{"startedAt":"2026-11-07T00:00:00Z"}}}]}
        execute.verify_migration_db_pod(pod,"long-db-preflight")
        bad=copy.deepcopy(pod)
        bad["spec"]["volumes"][0]["persistentVolumeClaim"]["claimName"]="other"
        with self.assertRaises(RuntimeError): execute.verify_migration_db_pod(bad,"long-db-preflight")
        bad=copy.deepcopy(pod)
        bad["spec"]["containers"][0]["volumeMounts"].append({"name":"fixture","mountPath":"/fixture"})
        with self.assertRaises(RuntimeError): execute.verify_migration_db_pod(bad,"long-db-preflight")
        bad=copy.deepcopy(pod)
        bad["spec"]["initContainers"]=[{"name":"unexpected"}]
        with self.assertRaises(RuntimeError): execute.verify_migration_db_pod(bad,"long-db-preflight")
        self.assertEqual(objects[0]["spec"]["ingress"],[])
        self.assertEqual(objects[0]["spec"]["egress"],[])
        self.assertFalse(any(c["name"] in ("worker","dubbing-worker") for c in pod["spec"]["containers"]))
