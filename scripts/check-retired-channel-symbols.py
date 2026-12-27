#!/usr/bin/env python3

import argparse
import os
import re
import sys

RETIRED_SYMBOLS = (
    ("internal/pkg/sourcechannel", "IsKnown", r"\bIsKnown\b"),
    ("internal/pkg/channelgroup", "SeedsWithCapability", r"\bSeedsWithCapability\b"),
    ("internal/pkg/channelgroup", "CapabilityString", r"\bCapabilityString\b"),
    ("internal/service", "NormalizeChannelType", r"\bNormalizeChannelType\b"),
    ("internal/service", "RefreshChannelGroupCapabilities", r"\bRefreshChannelGroupCapabilities\b"),
    ("internal/event", "TopicDialogueStarted", r"\bTopicDialogueStarted\b"),
    ("internal/event", "TopicDialogueEnded", r"\bTopicDialogueEnded\b"),
    ("internal/event", "DialogueStartedPayload", r"\bDialogueStartedPayload\b"),
    ("internal/event", "DialogueEndedPayload", r"\bDialogueEndedPayload\b"),
    ("internal/aiagent/agent/runtime", "PublishCustomerMessageWithType", r"\bPublishCustomerMessageWithType\b"),
    ("internal/model", "ChannelType", r"\bChannelType\b"),
)


def find_retired_symbols(root):
    findings = []
    scanned = 0
    for relative_dir, symbol, pattern in RETIRED_SYMBOLS:
        directory = os.path.join(root, relative_dir)
        if not os.path.isdir(directory):
            continue
        regex = re.compile(pattern)
        for dirpath, _, filenames in os.walk(directory):
            for filename in sorted(filenames):
                if not filename.endswith(".go") or filename.endswith("_test.go"):
                    continue
                path = os.path.join(dirpath, filename)
                scanned += 1
                with open(path, encoding="utf-8") as handle:
                    for line_number, line in enumerate(handle, 1):
                        if regex.search(line):
                            findings.append((os.path.relpath(path, root), line_number, symbol))
    return findings, scanned


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", default=os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "user-server"))
    args = parser.parse_args()
    if not os.path.isdir(args.root):
        print("❌ Go 源码目录不存在: %s" % args.root)
        return 2
    findings, scanned = find_retired_symbols(args.root)
    if findings:
        print("❌ 已退役渠道符号重新出现在生产代码中（共 %d 处）：" % len(findings))
        for path, line_number, symbol in findings:
            print("   %s:%d %s" % (path, line_number, symbol))
        return 1
    print("✅ 已退役渠道符号未回潮（检查 %d 条规则，扫描 %d 次文件）" % (len(RETIRED_SYMBOLS), scanned))
    return 0


if __name__ == "__main__":
    sys.exit(main())
