#!/usr/bin/env python3

import pathlib
import shutil
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parent.parent
GATE = "scripts/check-enum-consistency.sh"
FIXTURE_FILES = (
    GATE,
    "migrations/047_pg_enums.sql",
    "migrations/111_drop_unified_messages.sql",
    "user-server/internal/migration/migrations/v3_204_0_channel_brand_cleanup_migration.go",
    "user-server/internal/migration/migrations/v3_205_0_legacy_brand_schema_drop_migration.go",
    "user-server/internal/model/ai_agent.go",
    "user-server/internal/model/kb_workspace.go",
    "user-server/internal/service/intent_recognition.go",
)


class EnumConsistencyGateTest(unittest.TestCase):
    def run_gate(self, overrides=None):
        with tempfile.TemporaryDirectory(prefix="enum-consistency-") as directory:
            root = pathlib.Path(directory) / "repo"
            for name in FIXTURE_FILES:
                target = root / name
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ROOT / name, target)
            for name, content in (overrides or {}).items():
                target = root / name
                if content is None:
                    target.unlink()
                else:
                    target.parent.mkdir(parents=True, exist_ok=True)
                    target.write_text(content, encoding="utf-8")
            return subprocess.run(
                ["bash", str(root / GATE)],
                capture_output=True, text=True, check=False,
            )

    def test_current_models_and_retired_message_table_are_accepted(self):
        result = self.run_gate()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("[retired_unified_messages]", result.stdout)
        self.assertIn("[retired_platform_type_enum]", result.stdout)

    def test_missing_retirement_migration_is_rejected(self):
        result = self.run_gate({"migrations/111_drop_unified_messages.sql": None})
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_unified_messages]", result.stdout)

    def test_retirement_must_drop_the_message_table(self):
        result = self.run_gate({
            "migrations/111_drop_unified_messages.sql":
                "DROP TABLE IF EXISTS unified_replies;\n",
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_unified_messages]", result.stdout)

    def test_renamed_legacy_model_cannot_restore_the_table(self):
        result = self.run_gate({
            "user-server/internal/model/restored.go":
                'package model\nfunc (LegacyMessage) TableName() string { return "unified_messages" }\n',
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_unified_messages]", result.stdout)

    def test_dead_status_constants_cannot_satisfy_the_gate(self):
        result = self.run_gate({
            "user-server/internal/model/restored.go":
                'package model\ntype MessageStatus string\n'
                'const MessageStatusPending MessageStatus = "pending"\n',
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_unified_messages]", result.stdout)

    def test_missing_platform_enum_retirement_migration_is_rejected(self):
        result = self.run_gate({
            "user-server/internal/migration/migrations/v3_204_0_channel_brand_cleanup_migration.go": None,
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_platform_type_enum]", result.stdout)

    def test_retirement_must_keep_both_legacy_enum_names(self):
        source = (ROOT / "user-server/internal/migration/migrations/v3_204_0_channel_brand_cleanup_migration.go").read_text(encoding="utf-8")
        result = self.run_gate({
            "user-server/internal/migration/migrations/v3_204_0_channel_brand_cleanup_migration.go":
                source.replace('"channel_type_enum", ', ""),
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_platform_type_enum]", result.stdout)

    def test_restored_channel_type_constant_is_rejected(self):
        result = self.run_gate({
            "user-server/internal/model/restored_channel.go":
                'package model\ntype ChannelType string\nconst ChannelTypeDouyin ChannelType = "douyin"\n',
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_platform_type_enum]", result.stdout)

    def test_restored_platform_enum_table_binding_is_rejected(self):
        result = self.run_gate({
            "user-server/internal/model/restored_channel.go":
                'package model\nfunc (LegacyChannel) TableName() string { return "platform_type_enum" }\n',
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[retired_platform_type_enum]", result.stdout)

    def test_unparseable_active_enum_still_fails(self):
        migration = (ROOT / "migrations/047_pg_enums.sql").read_text(encoding="utf-8")
        result = self.run_gate({
            "migrations/047_pg_enums.sql": migration.replace(
                "CREATE TYPE embed_status_enum AS ENUM", "CREATE TYPE other_status_enum AS ENUM",
            ),
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[embed_status_enum] 无法从迁移文件解析出枚举值域", result.stdout)

    def test_missing_intent_dictionary_entry_still_fails(self):
        source = (ROOT / "user-server/internal/service/intent_recognition.go").read_text(encoding="utf-8")
        result = self.run_gate({
            "user-server/internal/service/intent_recognition.go": source.replace(
                'Type: IntentGreeting, Name: "打招呼问候",', 'Name: "打招呼问候",',
            ),
        })
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("[intent_dict] 常量存在但无词条", result.stdout)
        self.assertIn("IntentGreeting", result.stdout)


if __name__ == "__main__":
    unittest.main()
