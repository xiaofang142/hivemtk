import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


CHECKER_PATH = Path(__file__).with_name('check-i18n-coverage.py')
CHECKER_SPEC = importlib.util.spec_from_file_location('i18n_coverage_checker', CHECKER_PATH)
CHECKER = importlib.util.module_from_spec(CHECKER_SPEC)
CHECKER_SPEC.loader.exec_module(CHECKER)


class I18nTemplateReferenceTests(unittest.TestCase):
    def references(self, source):
        with tempfile.TemporaryDirectory(prefix='i18n-template-reference-') as directory:
            root = Path(directory)
            component = root / 'user-web/src/Example.vue'
            component.parent.mkdir(parents=True)
            component.write_text(source, encoding='utf-8')
            with patch.object(CHECKER, 'REPO_ROOT', root):
                exact, prefixes, literals = CHECKER.collect_literal_key_refs()
            return exact, prefixes, literals

    def test_literal_template_translation_is_an_exact_reference(self):
        exact, _, _ = self.references('const label = i18n.global.t(`common.save`)')
        self.assertIn('common.save', exact)

    def test_loop_object_values_preserve_template_suffix(self):
        exact, prefixes, _ = self.references('''
<template>
  <article v-for="provider in providers">{{ t(`channelAccess.${provider.key}.title`) }}</article>
</template>
<script setup>
const providers = [
  { key: 'telegram', load: () => api.list(), target: '/telegram/account' },
  { key: 'wecom', load: () => api.other(), target: '/wecom/application' }
]
</script>
''')
        self.assertTrue({'channelAccess.telegram.title', 'channelAccess.wecom.title'} <= exact)
        self.assertNotIn('channelAccess.telegram.description', exact)
        self.assertNotIn('channelAccess.', prefixes)

    def test_loop_string_values_do_not_include_unused_namespace_entries(self):
        exact, prefixes, _ = self.references('''
<template><input v-for="field in credentials" :placeholder="t(`application.${field}`)"></template>
<script setup>const credentials = ['agent_secret', 'callback_token']</script>
''')
        self.assertTrue({'application.agent_secret', 'application.callback_token'} <= exact)
        self.assertNotIn('application.adminOnly', exact)
        self.assertNotIn('application.', prefixes)

    def test_multiple_loop_domains_for_same_variable_are_all_counted(self):
        exact, _, _ = self.references('''
<template>
  <input v-for="field in identityFields" :label="t(`account.${field}`)">
  <input v-for="field in credentials" :label="t(`account.${field}`)">
</template>
<script setup>
const identityFields = ['name']
const credentials = ['token']
</script>
''')
        self.assertTrue({'account.name', 'account.token'} <= exact)

    def test_sibling_loop_domains_are_not_combined_for_distinct_translations(self):
        exact, _, _ = self.references('''
<template>
  <input v-for="field in identityFields" :label="t(`identity.${field}`)">
  <input v-for="field in credentials" :label="t(`credential.${field}`)">
</template>
<script setup>
const identityFields = ['name']
const credentials = ['token']
</script>
''')
        self.assertIn('identity.name', exact)
        self.assertIn('credential.token', exact)
        self.assertNotIn('identity.token', exact)
        self.assertNotIn('credential.name', exact)

    def test_loop_variable_does_not_escape_its_element(self):
        exact, _, _ = self.references('''
<template>
  <p v-for="field in fields">{{ t(`inside.${field}`) }}</p>
  <p>{{ t(`outside.${field}`) }}</p>
</template>
<script setup>const fields = ['name']</script>
''')
        self.assertIn('inside.name', exact)
        self.assertNotIn('outside.name', exact)

    def test_inner_loop_shadows_outer_variable(self):
        exact, _, _ = self.references('''
<template>
  <section v-for="field in identities">
    <p v-for="field in credentials">{{ t(`inside.${field}`) }}</p>
    <p>{{ t(`outside.${field}`) }}</p>
  </section>
</template>
<script setup>
const identities = ['name']
const credentials = ['token']
</script>
''')
        self.assertIn('inside.token', exact)
        self.assertIn('outside.name', exact)
        self.assertNotIn('inside.name', exact)
        self.assertNotIn('outside.token', exact)

    def test_dynamic_inner_loop_does_not_inherit_outer_domain(self):
        exact, _, _ = self.references('''
<template><section v-for="field in identities">
  <p v-for="field in response.fields">{{ t(`inside.${field}`) }}</p>
</section></template>
<script setup>const identities = ['name']</script>
''')
        self.assertNotIn('inside.name', exact)

    def test_self_closing_component_scope_ends_before_sibling(self):
        exact, _, _ = self.references('''
<template>
  <Field v-for="field in fields" :label="t(`inside.${field}`)" />
  <p>{{ t(`outside.${field}`) }}</p>
</template>
<script setup>const fields = ['name']</script>
''')
        self.assertIn('inside.name', exact)
        self.assertNotIn('outside.name', exact)

    def test_array_with_nested_calls_does_not_end_at_nested_bracket(self):
        exact, _, _ = self.references('''
<template><p v-for="item in providers">{{ $t(`provider.${item.key}.label`) }}</p></template>
<script setup>
const providers = [{ key: 'first', load: () => api.list(['a']) }, { key: 'second' }]
</script>
''')
        self.assertTrue({'provider.first.label', 'provider.second.label'} <= exact)

    def test_unknown_runtime_value_does_not_expand_namespace(self):
        exact, prefixes, _ = self.references('const label = t(`status.${response.reason}`)')
        self.assertNotIn('status.', prefixes)
        self.assertFalse(any(key.startswith('status.') for key in exact))

    def test_dynamic_collection_item_does_not_authorize_partial_domain(self):
        exact, _, _ = self.references('''
<template><p v-for="field in fields">{{ t(`account.${field}`) }}</p></template>
<script setup>const fields = ['name', response.field]</script>
''')
        self.assertNotIn('account.name', exact)

    def test_nested_object_field_does_not_supply_top_level_property(self):
        exact, _, _ = self.references('''
<template><p v-for="item in providers">{{ t(`provider.${item.key}.label`) }}</p></template>
<script setup>const providers = [{ nested: { key: 'hidden' } }]</script>
''')
        self.assertNotIn('provider.hidden.label', exact)

    def test_malformed_collection_is_not_expanded(self):
        exact, _, _ = self.references('''
<template><p v-for="field in fields">{{ t(`account.${field}`) }}</p></template>
<script setup>const fields = ['name', response.field)</script>
''')
        self.assertNotIn('account.name', exact)

    def test_unrelated_literals_do_not_supply_interpolation_values(self):
        exact, _, _ = self.references('''
const credentials = ['adminOnly']
const label = t(`application.${field}`)
''')
        self.assertNotIn('application.adminOnly', exact)

    def test_unrelated_method_template_is_not_translation_reference(self):
        exact, _, _ = self.references('const label = point.t(`common.unused`)')
        self.assertNotIn('common.unused', exact)

    def test_locale_files_do_not_create_their_own_references(self):
        with tempfile.TemporaryDirectory(prefix='i18n-template-locale-') as directory:
            root = Path(directory)
            locales = root / 'user-web/src/i18n/locales'
            locales.mkdir(parents=True)
            (locales / 'zh.json').write_text('{"unused": "t(`common.unused`)"}', encoding='utf-8')
            with patch.object(CHECKER, 'REPO_ROOT', root):
                exact, _, _ = CHECKER.collect_literal_key_refs()
            self.assertNotIn('common.unused', exact)


if __name__ == '__main__':
    unittest.main()
