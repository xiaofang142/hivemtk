import pathlib
import runpy
import unittest


AUDIT = runpy.run_path(str(pathlib.Path(__file__).with_name("menu-route-role-audit.py")))


class ChannelBindingPolicyTest(unittest.TestCase):
    def test_pending_detail_pages_keep_binding_capabilities(self):
        owners = {"dingtalkApp", "qq", "qqAccount", "telegramAccount", "wecomAccount", "whatsappCloud"}
        shapes = ("/api/channel-agent-bindings", "/api/channel-agent-bindings/by-agent/*")
        consumers = {shape: {("conversationList", True)} for shape in AUDIT["FORCED_CAPABILITY_SHAPES"]}
        consumers.update({shape: {(key, False) for key in owners} for shape in shapes})
        rules = dict(AUDIT["capability_rules"]([], [], consumers))
        for shape in shapes:
            with self.subTest(shape=shape):
                self.assertEqual(set(rules.get(shape, [])), owners)


if __name__ == "__main__":
    unittest.main()
