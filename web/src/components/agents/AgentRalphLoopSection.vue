<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">Ralph Loop</span>
          <q-icon name="info_outline" size="16px" class="section-title__info cursor-help">
            <q-tooltip max-width="360px" anchor="top middle" self="bottom middle">
              外层迭代验证：Agent 反复执行直到输出满足完成承诺，且/或验证命令退出码为
              0。需配置最大迭代次数与停止条件之一。
            </q-tooltip>
          </q-icon>
        </div>
        <p class="settings-section__hint">迭代执行直到输出满足完成承诺或验证命令通过。</p>
      </div>
      <div class="settings-section__actions">
        <q-toggle v-model="form.enabled" dense color="primary" label="启用" />
      </div>
    </div>

    <q-banner v-if="!form.enabled" rounded dense class="settings-info-banner">
      关闭时 Runner 不包装 Ralph Loop；与「规划模式」独立。
    </q-banner>

    <div v-else class="q-gutter-y-md q-mt-sm">
      <div class="app-form-field-grid app-form-field-grid--4col">
        <q-input
          v-model.number="form.max_iterations"
          dense
          outlined
          type="number"
          min="0"
          label="最大迭代次数"
          hint="0 表示不额外限制轮数上限"
        />
        <q-input
          v-model.number="form.verify_timeout_seconds"
          dense
          outlined
          type="number"
          min="0"
          suffix="秒"
          label="验证超时"
        />
        <q-input v-model="form.promise_tag_open" dense outlined label="承诺开始标签" placeholder="&lt;promise&gt;" />
        <q-input
          v-model="form.promise_tag_close"
          dense
          outlined
          :label="$t('agentSettings.ralphPromiseTagClose')"
          placeholder="&lt;/promise&gt;"
        />
      </div>
      <div class="app-form-field-grid app-form-field-grid--3col">
        <q-input
          v-model="form.completion_promise"
          dense
          outlined
          label="完成承诺 (completion_promise)"
          hint="输出包含该文本（默认在 &lt;promise&gt; 内）视为完成"
        />
        <q-input
          v-model="form.verify_command"
          dense
          outlined
          input-class="ar-mono"
          label="验证命令 (verify_command)"
          hint="每轮结束执行的 shell 命令，退出码 0 视为通过"
        />
        <q-input
          v-model="form.verify_work_dir"
          dense
          outlined
          input-class="ar-mono"
          :label="$t('agentAssembly.ralphVerifyWorkDir')"
          :placeholder="$t('agentAssembly.ralphVerifyWorkDirPlaceholder')"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { RalphLoopFormState } from '../../features/agents/ralphLoopConfig';

const form = defineModel<RalphLoopFormState>('form', { required: true });
</script>
