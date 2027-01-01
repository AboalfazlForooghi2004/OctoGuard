import unittest
from quota_projection import ContractError, Enrollment, FIELD, render_options, authorize_change

ID = "00000000-0000-0000-0000-000000000001"

class TestQuotaProjection(unittest.TestCase):
    def setUp(self):
        self.port = {"id": ID, "project_id": "project", "revision_number": 7,
                     "binding:vnic_type": "normal", "binding:vif_type": "ovs",
                     "binding:host_id": "a", "binding:profile": {},
                     "device_owner": "compute:nova", "status": "ACTIVE", FIELD: 20}
        self.enrollment = Enrollment("service", "project", ID, 40)

    def test_projection_create_update_migration_rebuild(self):
        for patch in ({}, {"name": "updated"}, {"binding:host_id": "b"},
                      {"binding:profile": {"migrating_to": "b"}},
                      {"device_owner": "", "binding:host_id": ""}):
            with self.subTest(patch=patch):
                opts = {"requested-chassis": "a"}
                self.assertEqual(render_options({**self.port, **patch}, "", opts),
                                 {"requested-chassis": "a", "ct-zone-limit": "20"})
                self.assertNotIn("ct-zone-limit", opts)

    def test_unenrolled(self):
        self.assertEqual(render_options({**self.port, FIELD: None}, "router", {}), {})

    def test_missing_invalid_competing(self):
        missing = dict(self.port)
        del missing[FIELD]
        with self.assertRaises(ContractError):
            render_options(missing, "", {})
        for v in (True, False, 0, -1, 2**32, "20", 20.5):
            with self.subTest(v=v), self.assertRaises(ContractError):
                render_options({**self.port, FIELD: v}, "", {})
        with self.assertRaises(ContractError):
            render_options(self.port, "", {"ct-zone-limit": "50"})

    def test_unsupported(self):
        for typ, patch in (("router", {}), ("virtual", {}), ("", {"binding:vnic_type": "direct"}),
                           ("", {"device_owner": "network:router_interface"})):
            with self.subTest(typ=typ, patch=patch), self.assertRaises(ContractError):
                render_options({**self.port, **patch}, typ, {})

    def test_authorized(self):
        self.assertEqual(authorize_change("service", self.enrollment, self.port, 7,
                                         {"port": {FIELD: 30}}), 30)

    def test_scope_and_revision(self):
        for principal, patch, revision in (
            ("foreign", {}, 7), ("service", {"project_id": "foreign"}, 7),
            ("service", {"id": "foreign"}, 7), ("service", {}, 6),
            ("service", {}, True), ("service", {"binding:profile": {"migrating_to": "b"}}, 7),
            ("service", {FIELD: None}, 7)):
            with self.subTest(principal=principal, patch=patch), self.assertRaises(ContractError):
                authorize_change(principal, self.enrollment, {**self.port, **patch},
                                 revision, {"port": {FIELD: 30}})

    def test_only_positive_bounded_field(self):
        for body in ({"port": {FIELD: 30, "name": "changed"}}, {"port": {}},
                     {"port": {FIELD: 0}}, {"port": {FIELD: None}},
                     {"port": {FIELD: 41}}, {"port": {FIELD: True}},
                     {"port": {FIELD: 20}}, {"port": {FIELD: "30"}}):
            with self.subTest(body=body), self.assertRaises(ContractError):
                authorize_change("service", self.enrollment, self.port, 7, body)

if __name__ == "__main__":
    unittest.main()
