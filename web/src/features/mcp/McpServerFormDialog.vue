<template>
  <AppDialog
    :model-value="modelValue"
    :title="row ? t('domains.mcpForm.editTitle') : t('domains.mcpForm.createTitle')"
    :subtitle="row ? t('domains.mcpForm.subtitle') : t('cap.mcp.wizard.subtitle')"
    size="lg"
    position="standard"
    icon="hub"
    persistent
    :loading="saving || importing || presetSaving"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <!-- 固定吸顶子栏：新建模式下的 3 入口切换 + 宿主机运行时就绪状态 -->
    <template v-if="!row" #subheader>
      <div class="mcp-wiz__subbar">
        <div class="cap-seg" role="tablist" :aria-label="t('cap.mcp.wizard.modeLabel')">
          <button
            v-for="tab in wizardTabs"
            :key="tab.value"
            type="button"
            role="tab"
            :aria-selected="activeMode === tab.value"
            :aria-pressed="activeMode === tab.value"
            @click="activeMode = tab.value"
          >
            <q-icon :name="tab.icon" size="15px" class="q-mr-xs" aria-hidden="true" />
            {{ tab.label }}
          </button>
        </div>
        <div v-if="runtimes.length" class="mcp-wiz__runtimes" :aria-label="t('cap.mcp.runtimes.label')">
          <span
            v-for="rt in runtimes"
            :key="rt.name"
            class="mcp-wiz__rt"
            :class="rt.available ? 'mcp-wiz__rt--ok' : 'mcp-wiz__rt--miss'"
            :title="rt.available ? `${rt.path}${rt.version ? ` (${rt.version})` : ''}` : t('cap.mcp.runtimes.missing')"
          >
            <i class="cap-dot" :class="rt.available ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
            {{ rt.name }}
          </span>
        </div>
      </div>
    </template>

    <!-- Tab 1: 精选模板一键接入 -->
    <section v-if="!row && activeMode === 'presets'" class="mcp-wiz__panel">
      <div class="mcp-wiz__preset-bar">
        <div class="cap-seg" role="group" :aria-label="t('cap.mcp.presets.categoryLabel')">
          <button
            v-for="cat in MCP_PRESET_CATEGORIES"
            :key="cat.value"
            type="button"
            :aria-pressed="presetCategory === cat.value"
            @click="presetCategory = cat.value"
          >
            {{ t(cat.labelKey) }}
          </button>
        </div>
        <q-input
          v-model="presetSearch"
          class="mcp-wiz__preset-search"
          dense
          outlined
          clearable
          :placeholder="t('cap.mcp.presets.searchPlaceholder')"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>
      </div>

      <!-- 选中模板后的极简确认卡 -->
      <div v-if="selectedPreset" class="mcp-wiz__preset-setup">
        <div class="mcp-wiz__preset-setup-head">
          <span class="cap-card__icon" aria-hidden="true"><q-icon :name="selectedPreset.icon" size="18px" /></span>
          <div class="mcp-wiz__preset-setup-info">
            <div class="mcp-wiz__preset-setup-title">{{ t(selectedPreset.nameKey) }}</div>
            <div class="mcp-wiz__preset-setup-desc">{{ t(selectedPreset.descKey) }}</div>
          </div>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="tune"
            :label="t('cap.mcp.wizard.customizeInManual')"
            @click="transferPresetToManual"
          />
          <q-btn flat dense round size="sm" icon="close" @click="selectedPreset = null" />
        </div>

        <div v-if="selectedPresetRuntimeMissing" class="cap-note" role="note">
          <q-icon name="warning_amber" size="16px" aria-hidden="true" />
          <span class="cap-note__body">
            {{ t('cap.mcp.runtimes.warnMissing', { runtime: selectedPreset.runtime }) }}
          </span>
        </div>

        <div class="mcp-form__grid-2">
          <q-input
            v-model="presetKeyOverride"
            dense
            outlined
            :label="t('domains.mcpForm.key')"
            :rules="[slugRule]"
            :hint="presetKeyConflict ? t('cap.mcp.wizard.keyConflictHint') : ''"
            :error="presetKeyConflict"
          />
          <q-input
            v-for="field in selectedPreset.fields"
            :key="field.key"
            v-model="presetFieldValues[field.key]"
            dense
            outlined
            :type="field.secret ? 'password' : 'text'"
            :label="t(field.labelKey)"
            :placeholder="field.placeholder"
            :hint="field.hintKey ? t(field.hintKey) : undefined"
          />
        </div>
        <p v-if="selectedPreset.fields.length === 0" class="mcp-wiz__preset-ready">
          <q-icon name="check_circle" size="16px" color="positive" aria-hidden="true" />
          {{ t('cap.mcp.presets.zeroConfigReady') }}
        </p>
        <p v-if="presetError" class="mcp-wiz__error" role="alert">{{ presetError }}</p>
      </div>

      <div v-else class="mcp-wiz__preset-grid">
        <button
          v-for="preset in filteredPresets"
          :key="preset.id"
          type="button"
          class="mcp-wiz__preset-card"
          :class="{ 'mcp-wiz__preset-card--installed': existingKeySet.has(preset.key) }"
          @click="pickPreset(preset)"
        >
          <div class="mcp-wiz__preset-card-head">
            <span class="mcp-wiz__preset-icon" aria-hidden="true">
              <q-icon :name="preset.icon" size="18px" />
            </span>
            <span class="mcp-wiz__preset-title">{{ t(preset.nameKey) }}</span>
            <span
              class="cap-tag"
              :class="
                existingKeySet.has(preset.key) ? 'cap-tag--ok' : isPresetRuntimeMissing(preset) ? 'cap-tag--watch' : ''
              "
            >
              {{ existingKeySet.has(preset.key) ? t('cap.mcp.presets.installed') : t(preset.badgeKey) }}
            </span>
          </div>
          <p class="mcp-wiz__preset-desc">{{ t(preset.descKey) }}</p>
          <div class="mcp-wiz__preset-foot">
            <span class="cap-mono">
              {{
                preset.transport === 'stdio'
                  ? `stdio · ${preset.runtime}`
                  : preset.transport === 'sse'
                    ? 'SSE'
                    : 'Streamable HTTP'
              }}
            </span>
            <span class="mcp-wiz__preset-cta">{{ t('cap.mcp.presets.configure') }} →</span>
          </div>
        </button>
      </div>
    </section>

    <!-- Tab 2: 粘贴 JSON 批量导入 -->
    <section v-else-if="!row && activeMode === 'json'" class="mcp-wiz__panel">
      <div class="mcp-wiz__json-head">
        <p class="mcp-wiz__hint">{{ t('cap.mcp.import.hint') }}</p>
        <div class="mcp-wiz__sample-btns">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            :label="t('cap.mcp.import.sampleHttp')"
            @click="fillJsonSample('http')"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            :label="t('cap.mcp.import.sampleStdio')"
            @click="fillJsonSample('stdio')"
          />
        </div>
      </div>
      <q-input
        v-model="jsonText"
        type="textarea"
        outlined
        :rows="8"
        class="mcp-wiz__json-input"
        :placeholder="jsonPlaceholder"
        :aria-label="t('cap.mcp.import.inputLabel')"
      />

      <div v-if="parsedJson.errors.length" class="cap-note cap-note--alert" role="alert">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <div class="cap-note__body">
          <div v-for="(err, idx) in parsedJson.errors" :key="idx">{{ err }}</div>
        </div>
      </div>

      <div v-if="parsedJson.items.length" class="mcp-wiz__import-list">
        <div class="mcp-wiz__import-head">
          <span>{{ t('cap.mcp.import.previewTitle', { n: parsedJson.items.length }) }}</span>
          <q-toggle v-model="importAutoTest" dense color="primary" :label="t('cap.mcp.import.autoTest')" />
        </div>
        <label
          v-for="item in parsedJson.items"
          :key="item.key"
          class="mcp-wiz__import-item"
          :class="{ 'mcp-wiz__import-item--conflict': item.conflict }"
        >
          <q-checkbox
            dense
            color="primary"
            :model-value="selectedImportKeys.has(item.key)"
            :disable="item.conflict"
            @update:model-value="toggleImportKey(item.key, Boolean($event))"
          />
          <div class="mcp-wiz__import-info">
            <div class="mcp-wiz__import-row">
              <strong>{{ item.name }}</strong>
              <code class="cap-mono">{{ item.key }}</code>
              <span class="cap-tag">{{ item.transport }}</span>
              <span v-if="item.hasSecrets" class="cap-tag cap-tag--pending">
                {{ t('cap.mcp.import.encryptedTag') }}
              </span>
              <span v-if="item.conflict" class="cap-tag cap-tag--watch">{{ t('cap.mcp.import.conflictTag') }}</span>
            </div>
            <div class="mcp-wiz__import-endpoint cap-mono">{{ item.endpointSummary }}</div>
          </div>
        </label>
      </div>
      <p v-if="importError" class="mcp-wiz__error" role="alert">{{ importError }}</p>
    </section>

    <!-- Tab 3 (或编辑态): 满宽对齐、节奏统一的渐进式手动配置表单 -->
    <q-form v-else class="mcp-form" @submit.prevent="save">
      <!-- 智能快速识别卡（仅新建态展示） -->
      <div v-if="!row" class="mcp-form__quick-box">
        <div class="mcp-form__quick-head">
          <span class="mcp-form__quick-title">
            <q-icon name="auto_fix_high" size="15px" aria-hidden="true" />
            {{ t('cap.mcp.wizard.quickLabel') }}
          </span>
          <div class="mcp-form__quick-examples">
            <button
              type="button"
              class="mcp-form__example-chip cap-mono"
              @click="applyQuickSample('https://mcp.context7.com/mcp')"
            >
              https://mcp.context7.com/mcp
            </button>
            <button
              type="button"
              class="mcp-form__example-chip cap-mono"
              @click="applyQuickSample('npx -y @playwright/mcp@latest')"
            >
              npx -y @playwright/mcp@latest
            </button>
          </div>
        </div>
        <div class="mcp-form__quick-row">
          <q-input
            v-model="quickLine"
            dense
            outlined
            clearable
            hide-bottom-space
            class="mcp-form__quick-input"
            :placeholder="t('cap.mcp.wizard.quickPlaceholder')"
            @keyup.enter.prevent="onApplyQuickLine"
          />
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            class="mcp-form__quick-btn"
            :label="t('cap.mcp.wizard.quickApply')"
            :disable="!quickLine.trim()"
            @click="onApplyQuickLine"
          />
        </div>
      </div>

      <!-- 区块 1：基本信息（等宽 2 列，100% 满宽对齐） -->
      <section class="mcp-form__section">
        <div class="mcp-form__section-title">{{ t('cap.mcp.wizard.sectionBasic') }}</div>
        <div class="mcp-form__grid-2">
          <q-input
            v-model="form.display_name"
            dense
            outlined
            hide-bottom-space
            :label="t('domains.mcpForm.displayName')"
            placeholder="Context7"
          />
          <q-input
            v-model="form.name"
            dense
            outlined
            hide-bottom-space
            class="mcp-form__mono-input"
            :label="t('domains.mcpForm.key')"
            placeholder="context7"
            :rules="[slugRule]"
            @update:model-value="markKeyEdited"
          />
        </div>
      </section>

      <!-- 区块 2：连接与传输（3 张紧凑场景卡 + 满宽端点输入） -->
      <section class="mcp-form__section">
        <div class="mcp-form__section-title">{{ t('domains.mcpForm.transport') }}</div>
        <div class="mcp-form__transport-grid" role="radiogroup" :aria-label="t('domains.mcpForm.transport')">
          <button
            v-for="opt in transportCards"
            :key="opt.value"
            type="button"
            role="radio"
            class="mcp-form__transport-card"
            :class="{ 'mcp-form__transport-card--active': form.transport === opt.value }"
            :aria-checked="form.transport === opt.value"
            @click="form.transport = opt.value"
          >
            <div class="mcp-form__transport-head">
              <q-icon :name="opt.icon" size="16px" aria-hidden="true" />
              <span class="mcp-form__transport-name">{{ opt.label }}</span>
              <span v-if="opt.recommended" class="cap-tag cap-tag--ok">{{ t('cap.mcp.wizard.recommended') }}</span>
            </div>
            <span class="mcp-form__transport-desc">{{ opt.desc }}</span>
          </button>
        </div>

        <q-input
          v-if="usesUrl"
          v-model="form.url"
          dense
          outlined
          hide-bottom-space
          class="mcp-form__mono-input"
          label="URL *"
          placeholder="https://mcp.example.com/mcp"
          :rules="[urlRule]"
        >
          <template #prepend><q-icon name="link" size="16px" /></template>
        </q-input>

        <div v-else class="mcp-form__stdio-grid">
          <div class="mcp-form__cmd-col">
            <q-input
              v-model="form.command"
              dense
              outlined
              hide-bottom-space
              class="mcp-form__mono-input"
              :label="t('domains.mcpForm.command')"
              placeholder="npx"
              :rules="[commandRule]"
            />
            <div class="mcp-form__cmd-chips">
              <button
                v-for="cmd in quickCommands"
                :key="cmd"
                type="button"
                class="mcp-form__example-chip cap-mono"
                @click="form.command = cmd"
              >
                {{ cmd }}
              </button>
            </div>
          </div>
          <q-input
            v-model="form.argsText"
            dense
            outlined
            autogrow
            type="textarea"
            class="mcp-form__mono-input"
            :label="t('domains.mcpForm.args')"
            :hint="t('domains.mcpForm.argsHint')"
          />
        </div>
      </section>

      <!-- 区块 3A：远程 HTTP/SSE 认证与请求头 -->
      <section v-if="usesUrl" class="mcp-form__section">
        <div class="mcp-form__section-head">
          <div class="mcp-form__section-title">{{ t('domains.mcpForm.apiAuth') }}</div>
          <div class="cap-seg" role="group" :aria-label="t('domains.mcpForm.authType')">
            <button
              v-for="seg in authModeSegments"
              :key="seg.value"
              type="button"
              :aria-pressed="authCategory === seg.value"
              @click="selectAuthCategory(seg.value)"
            >
              {{ seg.label }}
            </button>
          </div>
        </div>

        <div v-if="authCategory === 'api_key'" class="mcp-form__grid-2">
          <q-input
            v-model="form.auth_api_key"
            dense
            outlined
            hide-bottom-space
            :type="showSecret ? 'text' : 'password'"
            :label="t('domains.mcpForm.apiKey')"
            placeholder="sk-... / ghp_..."
          >
            <template #append>
              <q-btn
                flat
                dense
                round
                size="sm"
                :icon="showSecret ? 'visibility_off' : 'visibility'"
                @click="showSecret = !showSecret"
              />
            </template>
          </q-input>
          <q-input
            v-model="form.auth_header_name"
            dense
            outlined
            hide-bottom-space
            class="mcp-form__mono-input"
            :label="t('domains.mcpForm.headerName')"
            placeholder="Authorization"
            :hint="t('domains.mcpForm.headerHint')"
          />
        </div>

        <div v-else-if="authCategory === 'oauth2'" class="mcp-form__grid-2">
          <q-select
            v-model="form.auth_type"
            dense
            outlined
            hide-bottom-space
            emit-value
            map-options
            :label="t('cap.mcp.wizard.oauthGrantType')"
            :options="oauthSubOptions"
          />
          <q-input
            v-model="form.auth_header_name"
            dense
            outlined
            hide-bottom-space
            class="mcp-form__mono-input"
            :label="t('domains.mcpForm.headerName')"
            placeholder="Authorization"
          />
          <q-input
            v-model="form.auth_token_url"
            class="mcp-form__span-full mcp-form__mono-input"
            dense
            outlined
            hide-bottom-space
            label="Token URL"
            placeholder="https://provider/oauth/token"
          />
          <q-input v-model="form.auth_client_id" dense outlined hide-bottom-space label="Client ID" />
          <q-input
            v-model="form.auth_client_secret"
            dense
            outlined
            hide-bottom-space
            type="password"
            label="Client Secret"
          />
          <q-input
            v-model="form.auth_scope"
            dense
            outlined
            hide-bottom-space
            label="Scope"
            placeholder="openid profile"
          />
          <q-input
            v-model="form.auth_access_token"
            dense
            outlined
            hide-bottom-space
            type="password"
            :label="t('domains.mcpForm.accessToken')"
          />
          <q-input
            v-if="form.auth_type === 'oauth2_refresh'"
            v-model="form.auth_refresh_token"
            class="mcp-form__span-full"
            dense
            outlined
            hide-bottom-space
            type="password"
            label="Refresh Token"
          />
        </div>

        <!-- 自定义请求头（仅 HTTP 模式，独立成块） -->
        <div class="mcp-form__kv-block">
          <div class="mcp-form__section-head">
            <span class="mcp-form__sub-label">{{ t('domains.mcpForm.headers') }}</span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              color="primary"
              icon="add"
              :label="t('domains.mcpForm.addHeader')"
              @click="addPair('headers')"
            />
          </div>
          <p v-if="form.headers.length === 0" class="mcp-form__kv-empty">{{ t('cap.mcp.wizard.headersEmpty') }}</p>
          <div v-for="(item, index) in form.headers" :key="`header-${index}`" class="mcp-form__kv-row">
            <q-input
              v-model="item.key"
              dense
              outlined
              hide-bottom-space
              class="mcp-form__mono-input"
              :placeholder="t('domains.mcpForm.headerName')"
            />
            <q-input
              v-model="item.value"
              dense
              outlined
              hide-bottom-space
              :type="isSensitiveKey(item.key) ? 'password' : 'text'"
              :placeholder="t('domains.mcpForm.value')"
            />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="delete"
              color="negative"
              :aria-label="t('domains.mcpForm.removeHeader')"
              @click="removePair('headers', index)"
            />
          </div>
        </div>
      </section>

      <!-- 区块 3B：stdio 环境变量（仅 stdio 模式主显，语义清晰） -->
      <section v-else class="mcp-form__section">
        <div class="mcp-form__section-head">
          <div class="mcp-form__section-title">{{ t('domains.mcpForm.env') }}</div>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="add"
            :label="t('domains.mcpForm.addEnv')"
            @click="addPair('env')"
          />
        </div>
        <p v-if="form.env.length === 0" class="mcp-form__kv-empty">{{ t('cap.mcp.wizard.envEmpty') }}</p>
        <div v-for="(item, index) in form.env" :key="`env-${index}`" class="mcp-form__kv-row">
          <q-input
            v-model="item.key"
            dense
            outlined
            hide-bottom-space
            class="mcp-form__mono-input"
            :placeholder="t('domains.mcpForm.envKey')"
          />
          <q-input
            v-model="item.value"
            dense
            outlined
            hide-bottom-space
            :type="isSensitiveKey(item.key) ? 'password' : 'text'"
            :placeholder="t('domains.mcpForm.value')"
          />
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="delete"
            color="negative"
            :aria-label="t('domains.mcpForm.removeEnv')"
            @click="removePair('env', index)"
          />
        </div>
      </section>

      <!-- 区块 4：高级配置折叠区（满宽 2 列对齐） -->
      <q-expansion-item
        v-model="advancedOpen"
        class="mcp-wiz__advanced"
        dense
        icon="tune"
        :label="t('cap.mcp.wizard.advancedTitle')"
        :caption="t('cap.mcp.wizard.advancedCaption')"
      >
        <div class="mcp-form__advanced-body">
          <q-input
            v-model="form.description"
            dense
            outlined
            autogrow
            hide-bottom-space
            type="textarea"
            :label="t('domains.mcpForm.description')"
          />
          <div class="mcp-form__grid-2">
            <q-input
              v-model="form.tool_prefix"
              dense
              outlined
              class="mcp-form__mono-input"
              :label="t('domains.mcpForm.toolPrefix')"
              hint="Tools: mcp_{prefix}__{tool}"
            >
              <template #prepend>mcp_</template>
            </q-input>
            <q-input
              v-model.number="form.timeout_sec"
              dense
              outlined
              type="number"
              min="1"
              suffix="s"
              :label="t('domains.mcpForm.timeout')"
            />
            <q-select
              v-model="form.probe_mode"
              dense
              outlined
              emit-value
              map-options
              :label="t('domains.mcpForm.probeMode')"
              :options="probeModeOptions"
              :hint="t('domains.mcpForm.probeHint')"
            />
            <q-input
              v-model.number="form.session_reconnect_max"
              dense
              outlined
              type="number"
              min="0"
              max="10"
              :label="t('domains.mcpForm.reconnect')"
              :hint="t('domains.mcpForm.reconnectHint')"
            />
          </div>

          <!-- HTTP 模式下把罕见的环境变量收纳在高级区 -->
          <div v-if="usesUrl" class="mcp-form__kv-block">
            <div class="mcp-form__section-head">
              <span class="mcp-form__sub-label">{{ t('domains.mcpForm.env') }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="primary"
                icon="add"
                :label="t('domains.mcpForm.addEnv')"
                @click="addPair('env')"
              />
            </div>
            <div v-for="(item, index) in form.env" :key="`adv-env-${index}`" class="mcp-form__kv-row">
              <q-input
                v-model="item.key"
                dense
                outlined
                hide-bottom-space
                class="mcp-form__mono-input"
                :placeholder="t('domains.mcpForm.envKey')"
              />
              <q-input
                v-model="item.value"
                dense
                outlined
                hide-bottom-space
                :type="isSensitiveKey(item.key) ? 'password' : 'text'"
                :placeholder="t('domains.mcpForm.value')"
              />
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="delete"
                color="negative"
                :aria-label="t('domains.mcpForm.removeEnv')"
                @click="removePair('env', index)"
              />
            </div>
          </div>

          <div class="mcp-form__toggles">
            <q-toggle v-model="form.enabled" dense color="primary" :label="t('domains.mcpForm.enabled')" />
            <q-toggle
              v-model="form.require_user_credentials"
              dense
              color="primary"
              :label="t('domains.mcpForm.requireUserCredentials')"
            />
            <q-toggle v-model="form.allow_adhoc_http" dense color="warning" :label="t('domains.mcpForm.allowAdhoc')" />
          </div>
        </div>
      </q-expansion-item>

      <!-- 内联预检反馈 -->
      <div
        v-if="validatePreview"
        class="cap-note"
        :class="validatePreview.ok ? 'cap-note--info' : 'cap-note--alert'"
        role="status"
      >
        <q-icon :name="validatePreview.ok ? 'check_circle' : 'error_outline'" size="16px" aria-hidden="true" />
        <div class="cap-note__body">
          <div>{{ validatePreview.message }}</div>
          <div v-if="validatePreview.hint" class="q-mt-xs">{{ validatePreview.hint }}</div>
          <div v-if="validatePreview.toolNames.length" class="mcp-wiz__tool-chips q-mt-xs">
            <span v-for="tn in validatePreview.toolNames.slice(0, 10)" :key="tn" class="cap-tag cap-mono">
              {{ tn }}
            </span>
            <span v-if="validatePreview.toolNames.length > 10" class="cap-tag">
              +{{ validatePreview.toolNames.length - 10 }}
            </span>
          </div>
        </div>
      </div>

      <div v-if="serverError" class="mcp-wiz__error" role="alert">{{ serverError }}</div>
    </q-form>

    <template #actions>
      <!-- 模板确认操作 -->
      <template v-if="!row && activeMode === 'presets'">
        <q-btn flat rounded no-caps :label="t('domains.mcpForm.cancel')" @click="$emit('update:modelValue', false)" />
        <q-space />
        <q-btn
          v-if="selectedPreset"
          color="primary"
          rounded
          unelevated
          no-caps
          icon="science"
          :label="t('cap.mcp.presets.installAndTest')"
          :loading="presetSaving"
          :disable="!canSubmitPreset"
          @click="submitPreset"
        />
      </template>

      <!-- JSON 批量导入操作 -->
      <template v-else-if="!row && activeMode === 'json'">
        <q-btn flat rounded no-caps :label="t('domains.mcpForm.cancel')" @click="$emit('update:modelValue', false)" />
        <q-space />
        <q-btn
          color="primary"
          rounded
          unelevated
          no-caps
          icon="download"
          :label="t('cap.mcp.import.submitBtn', { n: selectedImportItems.length })"
          :loading="importing"
          :disable="selectedImportItems.length === 0"
          @click="submitJsonImport"
        />
      </template>

      <!-- 手动表单操作 -->
      <template v-else>
        <q-btn
          outline
          rounded
          no-caps
          color="secondary"
          icon="rule"
          :label="t('domains.mcpForm.validate')"
          :loading="validating"
          :disable="!canSave || saving"
          @click="runValidate"
        />
        <q-btn
          outline
          rounded
          no-caps
          color="primary"
          icon="science"
          :label="t('cap.mcp.wizard.saveAndTest')"
          :loading="testing"
          :disable="!canSave || saving"
          @click="saveAndTest"
        />
        <q-space />
        <span v-if="!canSave" class="mcp-form__missing-hint">{{ missingFieldsHint }}</span>
        <q-btn flat rounded no-caps :label="t('domains.mcpForm.cancel')" @click="$emit('update:modelValue', false)" />
        <q-btn
          color="primary"
          rounded
          unelevated
          no-caps
          data-test="mcp-server-save"
          :label="row ? t('domains.mcpForm.save') : t('domains.mcpForm.create')"
          :loading="saving"
          :disable="!canSave"
          @click="save"
        />
      </template>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import { useMcpStore } from '../../stores/mcp';
import type { McpRuntimeStatus, McpServerRow, McpTransport } from './types';
import {
  MCP_PRESETS,
  MCP_PRESET_CATEGORIES,
  buildPayloadFromPreset,
  type McpPreset,
  type McpPresetCategory,
} from './presets';
import { parseMcpJsonImport } from './importers';
import { mcpTestNotify } from './utils';
import { useMcpServerForm } from './useMcpServerForm';

export type McpWizardMode = 'presets' | 'json' | 'manual';

const { t } = useI18n();
const $q = useQuasar();
const mcpStore = useMcpStore();

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    row: McpServerRow | null;
    initialMode?: McpWizardMode;
    initialPresetId?: string;
    initialQuickInput?: string;
    existingKeys?: string[];
    runtimes?: McpRuntimeStatus[];
  }>(),
  {
    initialMode: 'presets',
    initialPresetId: '',
    initialQuickInput: '',
    existingKeys: () => [],
    runtimes: () => [],
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  saved: [row: McpServerRow];
  tested: [];
}>();

const activeMode = ref<McpWizardMode>('presets');
const advancedOpen = ref(false);
const quickLine = ref('');
const showSecret = ref(false);

// 模板状态
const presetCategory = ref<McpPresetCategory>('all');
const presetSearch = ref('');
const selectedPreset = ref<McpPreset | null>(null);
const presetKeyOverride = ref('');
const presetFieldValues = reactive<Record<string, string>>({});
const presetSaving = ref(false);
const presetError = ref('');

// JSON 导入状态
const jsonText = ref('');
const importAutoTest = ref(true);
const importing = ref(false);
const importError = ref('');
const selectedImportKeys = ref<Set<string>>(new Set());

const quickCommands = ['npx', 'uvx', 'node', 'docker'];

const jsonPlaceholder = `{
  "mcpServers": {
    "context7": {
      "type": "streamableHttp",
      "url": "https://mcp.context7.com/mcp"
    }
  }
}`;

const wizardTabs = computed(() => [
  { value: 'presets' as const, label: t('cap.mcp.wizard.tabPresets'), icon: 'apps' },
  { value: 'json' as const, label: t('cap.mcp.wizard.tabJson'), icon: 'data_object' },
  { value: 'manual' as const, label: t('cap.mcp.wizard.tabManual'), icon: 'tune' },
]);

const transportCards = computed<
  Array<{ value: McpTransport; label: string; desc: string; icon: string; recommended?: boolean }>
>(() => [
  {
    value: 'streamable_http',
    label: 'Streamable HTTP',
    desc: t('cap.mcp.wizard.transportHttpDesc'),
    icon: 'cloud',
    recommended: true,
  },
  {
    value: 'stdio',
    label: 'stdio',
    desc: t('cap.mcp.wizard.transportStdioDesc'),
    icon: 'terminal',
  },
  {
    value: 'sse',
    label: 'SSE',
    desc: t('cap.mcp.wizard.transportSseDesc'),
    icon: 'stream',
  },
]);

const authModeSegments = computed(() => [
  { value: 'none' as const, label: t('cap.mcp.wizard.authNone') },
  { value: 'api_key' as const, label: 'API Key / Bearer' },
  { value: 'oauth2' as const, label: 'OAuth2' },
]);

const oauthSubOptions = computed(() => authTypeOptions.filter((o) => o.value.startsWith('oauth2')));

const existingKeySet = computed(() => new Set(props.existingKeys.map((k) => k.trim().toLowerCase())));
const runtimeMap = computed(() => new Map(props.runtimes.map((r) => [r.name, r])));

const {
  form,
  saving,
  testing,
  validating,
  serverError,
  validatePreview,
  usesUrl,
  canSave,
  authTypeOptions,
  probeModeOptions,
  save,
  runValidate,
  saveAndTest,
  addPair,
  removePair,
  markKeyEdited,
  applyQuickInput,
  slugRule,
  urlRule,
  commandRule,
  isSensitiveKey,
} = useMcpServerForm(props, emit);

const authCategory = computed<'none' | 'api_key' | 'oauth2'>(() => {
  if (!form.auth_type) return 'none';
  if (form.auth_type.startsWith('oauth2')) return 'oauth2';
  return 'api_key';
});

function selectAuthCategory(cat: 'none' | 'api_key' | 'oauth2') {
  if (cat === 'none') {
    form.auth_type = '';
  } else if (cat === 'api_key') {
    form.auth_type = 'api_key';
  } else if (!form.auth_type.startsWith('oauth2')) {
    form.auth_type = 'oauth2_client_credentials';
  }
}

const missingFieldsHint = computed(() => {
  const needsKey = slugRule(form.name) !== true;
  const needsEndpoint = usesUrl.value ? urlRule(form.url) !== true : commandRule(form.command) !== true;
  if (needsKey && needsEndpoint) {
    return usesUrl.value ? t('cap.mcp.wizard.needKeyAndUrl') : t('cap.mcp.wizard.needKeyAndCmd');
  }
  if (needsKey) return t('cap.mcp.wizard.needKey');
  return usesUrl.value ? t('cap.mcp.wizard.needUrl') : t('cap.mcp.wizard.needCmd');
});

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return;
    advancedOpen.value = Boolean(props.row);
    showSecret.value = false;
    presetError.value = '';
    importError.value = '';
    jsonText.value = '';
    selectedImportKeys.value = new Set();
    quickLine.value = props.initialQuickInput || '';
    if (props.row) {
      activeMode.value = 'manual';
      selectedPreset.value = null;
      return;
    }
    activeMode.value = props.initialMode || 'presets';
    if (props.initialPresetId) {
      const target = MCP_PRESETS.find((p) => p.id === props.initialPresetId);
      if (target) {
        activeMode.value = 'presets';
        pickPreset(target);
      }
    } else {
      selectedPreset.value = null;
    }
    if (props.initialQuickInput) {
      activeMode.value = 'manual';
      applyQuickInput(props.initialQuickInput);
    }
  },
);

const filteredPresets = computed(() => {
  const kw = presetSearch.value.trim().toLowerCase();
  return MCP_PRESETS.filter((p) => {
    if (presetCategory.value !== 'all' && p.category !== presetCategory.value) return false;
    if (!kw) return true;
    return (
      t(p.nameKey).toLowerCase().includes(kw) ||
      p.key.toLowerCase().includes(kw) ||
      t(p.descKey).toLowerCase().includes(kw)
    );
  });
});

function isPresetRuntimeMissing(preset: McpPreset): boolean {
  if (!preset.runtime || props.runtimes.length === 0) return false;
  const rt = runtimeMap.value.get(preset.runtime);
  return rt ? !rt.available : false;
}

const selectedPresetRuntimeMissing = computed(() =>
  selectedPreset.value ? isPresetRuntimeMissing(selectedPreset.value) : false,
);

function pickPreset(preset: McpPreset) {
  selectedPreset.value = preset;
  presetError.value = '';
  let candidateKey = preset.key;
  if (existingKeySet.value.has(candidateKey)) {
    let n = 2;
    while (existingKeySet.value.has(`${preset.key}-${n}`)) n++;
    candidateKey = `${preset.key}-${n}`;
  }
  presetKeyOverride.value = candidateKey;
  for (const k of Object.keys(presetFieldValues)) delete presetFieldValues[k];
  for (const field of preset.fields) {
    presetFieldValues[field.key] = field.defaultValue ?? '';
  }
}

const presetKeyConflict = computed(() => existingKeySet.value.has(presetKeyOverride.value.trim().toLowerCase()));

const canSubmitPreset = computed(() => {
  const p = selectedPreset.value;
  if (!p) return false;
  if (slugRule(presetKeyOverride.value) !== true || presetKeyConflict.value) return false;
  for (const f of p.fields) {
    if (f.required && !(presetFieldValues[f.key] ?? '').trim()) return false;
  }
  return true;
});

function transferPresetToManual() {
  const p = selectedPreset.value;
  if (!p) return;
  const payload = buildPayloadFromPreset(p, presetFieldValues, presetKeyOverride.value, {
    name: t(p.nameKey),
    description: t(p.descKey),
  });
  const cfg = JSON.parse(payload.config_json ?? '{}');
  form.name = payload.key;
  form.display_name = payload.name;
  form.description = payload.description ?? '';
  form.transport = cfg.transport || 'streamable_http';
  form.url = cfg.url || '';
  form.command = cfg.command || '';
  form.argsText = Array.isArray(cfg.args) ? cfg.args.join('\n') : '';
  form.headers = Object.entries(cfg.headers ?? {}).map(([key, value]) => ({ key, value: String(value) }));
  form.env = Object.entries(cfg.env ?? {}).map(([key, value]) => ({ key, value: String(value) }));
  form.auth_type = cfg.auth?.type || '';
  form.auth_api_key = cfg.auth?.api_key || '';
  form.timeout_sec = cfg.timeout_sec || 60;
  form.probe_mode = cfg.probe_mode || 'full_handshake';
  markKeyEdited();
  activeMode.value = 'manual';
}

async function submitPreset() {
  const p = selectedPreset.value;
  if (!p || !canSubmitPreset.value || presetSaving.value) return;
  presetSaving.value = true;
  presetError.value = '';
  try {
    const payload = buildPayloadFromPreset(p, presetFieldValues, presetKeyOverride.value, {
      name: t(p.nameKey),
      description: t(p.descKey),
    });
    const created = await mcpStore.addServer(payload);
    try {
      const testRes = await mcpStore.test(created.id);
      $q.notify(mcpTestNotify(testRes));
    } catch {
      $q.notify({ type: 'positive', message: t('cap.mcp.presets.savedOnly') });
    }
    emit('saved', created);
    emit('update:modelValue', false);
  } catch (err) {
    presetError.value = err instanceof Error ? err.message : t('cap.mcp.presets.installFailed');
  } finally {
    presetSaving.value = false;
  }
}

function fillJsonSample(kind: 'http' | 'stdio') {
  jsonText.value =
    kind === 'http'
      ? JSON.stringify(
          {
            mcpServers: {
              context7: {
                type: 'streamableHttp',
                url: 'https://mcp.context7.com/mcp',
              },
            },
          },
          null,
          2,
        )
      : JSON.stringify(
          {
            mcpServers: {
              playwright: {
                command: 'npx',
                args: ['-y', '@playwright/mcp@latest'],
              },
            },
          },
          null,
          2,
        );
}

const parsedJson = computed(() => parseMcpJsonImport(jsonText.value, props.existingKeys));

watch(parsedJson, (res) => {
  const next = new Set<string>();
  for (const item of res.items) {
    if (!item.conflict) next.add(item.key);
  }
  selectedImportKeys.value = next;
});

function toggleImportKey(key: string, checked: boolean) {
  const next = new Set(selectedImportKeys.value);
  if (checked) next.add(key);
  else next.delete(key);
  selectedImportKeys.value = next;
}

const selectedImportItems = computed(() => parsedJson.value.items.filter((it) => selectedImportKeys.value.has(it.key)));

async function submitJsonImport() {
  const items = selectedImportItems.value;
  if (!items.length || importing.value) return;
  importing.value = true;
  importError.value = '';
  let okCount = 0;
  let lastCreated: McpServerRow | null = null;
  const errs: string[] = [];
  try {
    for (const item of items) {
      try {
        const created = await mcpStore.addServer(item.payload);
        okCount++;
        lastCreated = created;
        if (importAutoTest.value) {
          await mcpStore.test(created.id).catch(() => undefined);
        }
      } catch (err) {
        errs.push(`${item.key}: ${err instanceof Error ? err.message : String(err)}`);
      }
    }
    if (okCount > 0 && lastCreated) {
      $q.notify({
        type: errs.length ? 'warning' : 'positive',
        message: errs.length
          ? t('cap.mcp.import.partialToast', { ok: okCount, fail: errs.length })
          : t('cap.mcp.import.successToast', { n: okCount }),
      });
      emit('saved', lastCreated);
      if (errs.length === 0) {
        emit('update:modelValue', false);
      } else {
        importError.value = errs.join('；');
      }
    } else {
      importError.value = errs.join('；') || t('cap.mcp.import.failed');
    }
  } finally {
    importing.value = false;
  }
}

function applyQuickSample(sample: string) {
  quickLine.value = sample;
  onApplyQuickLine();
}

function onApplyQuickLine() {
  if (applyQuickInput(quickLine.value)) {
    $q.notify({ type: 'info', message: t('cap.mcp.wizard.quickApplied'), timeout: 1800 });
  }
}
</script>

<style scoped lang="sass">
.mcp-wiz__subbar
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-5)
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-bg-1)

.mcp-wiz__runtimes
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)

.mcp-wiz__rt
  display: inline-flex
  align-items: center
  gap: 6px
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-1)

.mcp-wiz__rt--miss
  color: var(--nt-text-3)

.mcp-wiz__panel
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.mcp-wiz__preset-bar
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-wiz__preset-search
  flex: 0 1 220px
  min-width: 160px

.mcp-wiz__preset-grid
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-3)
  max-height: 420px
  overflow-y: auto
  padding-right: 2px

@media (max-width: 760px)
  .mcp-wiz__preset-grid
    grid-template-columns: repeat(2, minmax(0, 1fr))

@media (max-width: 520px)
  .mcp-wiz__preset-grid
    grid-template-columns: 1fr

.mcp-wiz__preset-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  color: inherit
  font: inherit
  text-align: left
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.mcp-wiz__preset-card--installed
  border-color: color-mix(in srgb, var(--nt-success) 38%, transparent)

.mcp-wiz__preset-card-head
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.mcp-wiz__preset-icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.mcp-wiz__preset-title
  flex: 1
  min-width: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.mcp-wiz__preset-desc
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  display: -webkit-box
  -webkit-line-clamp: 2
  -webkit-box-orient: vertical
  overflow: hidden

.mcp-wiz__preset-foot
  display: flex
  align-items: center
  justify-content: space-between
  margin-top: auto
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.mcp-wiz__preset-cta
  color: var(--nt-accent)
  font-weight: 500

.mcp-wiz__preset-setup
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-4)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-accent-border)
  background: var(--nt-data-bg)

.mcp-wiz__preset-setup-head
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)

.mcp-wiz__preset-setup-info
  flex: 1
  min-width: 0

.mcp-wiz__preset-setup-title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600

.mcp-wiz__preset-setup-desc
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  margin-top: 2px

.mcp-wiz__preset-ready
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)

.mcp-wiz__json-head
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-wiz__sample-btns
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.mcp-wiz__hint
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.mcp-wiz__json-input :deep(textarea)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.mcp-wiz__import-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  max-height: 240px
  overflow-y: auto

.mcp-wiz__import-head
  display: flex
  align-items: center
  justify-content: space-between
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.mcp-wiz__import-item
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)
  cursor: pointer

.mcp-wiz__import-item--conflict
  opacity: 0.72

.mcp-wiz__import-info
  flex: 1
  min-width: 0

.mcp-wiz__import-row
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)

.mcp-wiz__import-endpoint
  margin-top: 2px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

// ── 手动配置表单：独立全宽网格，不受全局 280px/72ch 列上限挤压，左右边缘严格对齐 ──
.mcp-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)
  width: 100%

.mcp-form__quick-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  border-radius: var(--nt-radius-m)
  border: 1px dashed var(--nt-accent-border)
  background: color-mix(in srgb, var(--nt-accent-soft) 65%, transparent)

.mcp-form__quick-head
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-form__quick-title
  display: inline-flex
  align-items: center
  gap: 6px
  color: var(--nt-accent)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.mcp-form__quick-examples
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)

.mcp-form__example-chip
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)

.mcp-form__quick-row
  display: flex
  align-items: stretch
  gap: var(--nt-space-2)

.mcp-form__quick-input
  flex: 1 1 auto
  min-width: 0

.mcp-form__quick-btn
  flex: none
  padding: 0 var(--nt-space-3)

.mcp-form__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.mcp-form__section-head
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-form__section-title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  letter-spacing: 0.02em

.mcp-form__sub-label
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.mcp-form__grid-2
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)
  width: 100%

@media (max-width: 640px)
  .mcp-form__grid-2
    grid-template-columns: 1fr

.mcp-form__span-full
  grid-column: 1 / -1

.mcp-form__mono-input :deep(input),
.mcp-form__mono-input :deep(textarea)
  font-family: var(--nt-font-mono)

.mcp-form__transport-grid
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  gap: var(--nt-space-3)
  width: 100%

@media (max-width: 640px)
  .mcp-form__transport-grid
    grid-template-columns: 1fr

.mcp-form__transport-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  color: inherit
  font: inherit
  text-align: left
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-border-2)
    background: var(--nt-tile-hover)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.mcp-form__transport-card--active
  border-color: var(--nt-accent-border)
  background: var(--nt-accent-soft)

.mcp-form__transport-head
  display: flex
  align-items: center
  gap: 6px
  color: var(--nt-text-0)

.mcp-form__transport-card--active .mcp-form__transport-head > .q-icon
  color: var(--nt-accent)

.mcp-form__transport-name
  font-size: var(--nt-fs-panel)
  font-weight: 600

.mcp-form__transport-desc
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.mcp-form__stdio-grid
  display: grid
  grid-template-columns: minmax(180px, 0.9fr) minmax(0, 1.6fr)
  gap: var(--nt-space-3)
  align-items: start

@media (max-width: 640px)
  .mcp-form__stdio-grid
    grid-template-columns: 1fr

.mcp-form__cmd-col
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.mcp-form__cmd-chips
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.mcp-form__kv-block
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-0)
  background: var(--nt-tile-bg)

.mcp-form__kv-empty
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.mcp-form__kv-row
  display: grid
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) auto
  gap: var(--nt-space-2)
  align-items: center

.mcp-wiz__advanced
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  overflow: hidden

.mcp-form__advanced-body
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-4) var(--nt-space-4)
  border-top: 1px solid var(--nt-border-0)

.mcp-form__toggles
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-1)

.mcp-form__missing-hint
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  margin-right: var(--nt-space-2)

.mcp-wiz__tool-chips
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.mcp-wiz__error
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
</style>
