import contextlib
import importlib.util
import io
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


CHECKER_PATH = Path(__file__).with_name('check_model_migration.py')
CHECKER_SPEC = importlib.util.spec_from_file_location('model_migration_checker', CHECKER_PATH)
CHECKER = importlib.util.module_from_spec(CHECKER_SPEC)
CHECKER_SPEC.loader.exec_module(CHECKER)


class ModelMigrationTableViewTests(unittest.TestCase):
    def run_checker(self, declarations, registrations):
        with tempfile.TemporaryDirectory(prefix='model-migration-check-') as directory:
            root = Path(directory)
            server = root / 'user-server'
            models = server / 'internal/model'
            models.mkdir(parents=True)
            (models / 'models.go').write_text(declarations, encoding='utf-8')
            migrate = server / 'internal/pkg/db/migrate.go'
            migrate.parent.mkdir(parents=True)
            migrate.write_text(registrations, encoding='utf-8')
            output = io.StringIO()
            with patch.multiple(CHECKER, ROOT=str(root), USER_SERVER=str(server), MIGRATE=str(migrate)):
                with contextlib.redirect_stdout(output):
                    result = CHECKER.main()
            return result, output.getvalue()

    def declaration(self, name, table):
        return (
            f'type {name} struct {{\n ID uint `gorm:"primaryKey"`\n}}\n'
            f'func ({name}) TableName() string {{ return "{table}" }}\n'
        )

    def test_registered_canonical_models_cover_explicit_same_table_views(self):
        declarations = ''.join([
            self.declaration('ProfileEvidencePolicy', 'agent_quality_policies'),
            self.declaration('AgentQualityPolicy', 'agent_quality_policies'),
            self.declaration('ProfileTagReceipt', 'agent_quality_receipts'),
            self.declaration('AgentQualityReceipt', 'agent_quality_receipts'),
        ])
        result, output = self.run_checker(
            declarations, '&model.AgentQualityPolicy{}, &model.AgentQualityReceipt{}',
        )
        self.assertEqual(result, 0, output)

    def test_view_does_not_hide_missing_canonical_registration(self):
        declarations = (
            self.declaration('ProfileEvidencePolicy', 'agent_quality_policies')
            + self.declaration('AgentQualityPolicy', 'agent_quality_policies')
        )
        result, output = self.run_checker(declarations, '')
        self.assertEqual(result, 1, output)
        self.assertIn('ProfileEvidencePolicy', output)
        self.assertIn('AgentQualityPolicy', output)

    def test_view_with_changed_table_still_requires_registration(self):
        declarations = (
            self.declaration('ProfileEvidencePolicy', 'different_policies')
            + self.declaration('AgentQualityPolicy', 'agent_quality_policies')
        )
        result, output = self.run_checker(declarations, '&model.AgentQualityPolicy{}')
        self.assertEqual(result, 1, output)
        self.assertIn('ProfileEvidencePolicy', output)

    def test_registration_without_canonical_model_definition_does_not_cover_view(self):
        declarations = self.declaration('ProfileEvidencePolicy', 'agent_quality_policies')
        result, output = self.run_checker(declarations, '&model.AgentQualityPolicy{}')
        self.assertEqual(result, 1, output)
        self.assertIn('ProfileEvidencePolicy', output)

    def test_unlisted_same_table_model_still_requires_registration(self):
        declarations = (
            self.declaration('UnregisteredPolicy', 'agent_quality_policies')
            + self.declaration('AgentQualityPolicy', 'agent_quality_policies')
        )
        result, output = self.run_checker(declarations, '&model.AgentQualityPolicy{}')
        self.assertEqual(result, 1, output)
        self.assertIn('UnregisteredPolicy', output)


if __name__ == '__main__':
    unittest.main()
