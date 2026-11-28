import { globalIgnores } from 'eslint/config'
import pluginVue from 'eslint-plugin-vue'
import { vueTsConfigs, withVueTs } from '@vue/eslint-config-typescript'
import skipFormatting from 'eslint-config-prettier/flat'

export default withVueTs(
  globalIgnores(['dist/', 'coverage/', 'node_modules/']),
  pluginVue.configs['flat/recommended'],
  vueTsConfigs.recommended,
  {
    name: 'app/no-raw-html',
    rules: {
      // LLM and user text is always rendered as plain text (FR-CNT-13).
      'vue/no-v-html': 'error',
    },
  },
  // Last: switches off every rule that conflicts with Prettier.
  skipFormatting,
)
