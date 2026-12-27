#!/usr/bin/env python3

import importlib.util
import os
import sys
import tempfile
import unittest

SCRIPT_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), "check-retired-channel-symbols.py")
SPEC = importlib.util.spec_from_file_location("check_retired_channel_symbols", SCRIPT_PATH)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class RetiredChannelSymbolsTest(unittest.TestCase):
    def test_clean_tree_passes(self):
        with tempfile.TemporaryDirectory() as root:
            target = os.path.join(root, "internal", "service")
            os.makedirs(target)
            with open(os.path.join(target, "clean.go"), "w", encoding="utf-8") as handle:
                handle.write("package service\nfunc validName() {}\n")
            findings, scanned = MODULE.find_retired_symbols(root)
            self.assertEqual(findings, [])
            self.assertEqual(scanned, 2)

    def test_retired_symbols_are_detected(self):
        with tempfile.TemporaryDirectory() as root:
            cases = {
                "internal/pkg/sourcechannel/sourcechannel.go": ("package sourcechannel\nfunc IsKnown() {}\n", "IsKnown"),
                "internal/pkg/channelgroup/channelgroup.go": ("package channelgroup\nfunc SeedsWithCapability() {}\nfunc CapabilityString() {}\n", "SeedsWithCapability"),
                "internal/service/service.go": ("package service\nfunc NormalizeChannelType() {}\nfunc RefreshChannelGroupCapabilities() {}\n", "RefreshChannelGroupCapabilities"),
                "internal/event/types.go": ("package event\nconst TopicDialogueStarted = 1\nconst TopicDialogueEnded = 2\n", "TopicDialogueEnded"),
                "internal/aiagent/agent/runtime/publisher.go": ("package runtime\nfunc PublishCustomerMessageWithType() {}\n", "PublishCustomerMessageWithType"),
                "internal/model/model.go": ("package model\ntype ChannelType string\n", "ChannelType"),
            }
            for relative_path, (content, _) in cases.items():
                full_path = os.path.join(root, relative_path)
                os.makedirs(os.path.dirname(full_path), exist_ok=True)
                with open(full_path, "w", encoding="utf-8") as handle:
                    handle.write(content)
            findings, _ = MODULE.find_retired_symbols(root)
            symbols = {symbol for _, _, symbol in findings}
            self.assertTrue({"IsKnown", "SeedsWithCapability", "CapabilityString", "NormalizeChannelType", "RefreshChannelGroupCapabilities", "TopicDialogueStarted", "TopicDialogueEnded", "PublishCustomerMessageWithType", "ChannelType"}.issubset(symbols))

    def test_test_files_are_excluded(self):
        with tempfile.TemporaryDirectory() as root:
            target = os.path.join(root, "internal", "service")
            os.makedirs(target)
            with open(os.path.join(target, "legacy_test.go"), "w", encoding="utf-8") as handle:
                handle.write("package service\nfunc TestNormalizeChannelType() {}\n")
            findings, scanned = MODULE.find_retired_symbols(root)
            self.assertEqual(findings, [])
            self.assertEqual(scanned, 0)


if __name__ == "__main__":
    unittest.main()
