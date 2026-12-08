<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">A2A 端点</span>
        </div>
        <p class="settings-section__hint">
          将本 Agent 暴露为 A2A 服务，供同工作区 <code>call_agent</code> 或外部客户端调用。
        </p>
      </div>
      <div v-if="card" class="settings-section__actions">
        <q-toggle :model-value="card.enabled" color="primary" label="启用 A2A" @update:model-value="setCardEnabled" />
      </div>
    </div>

    <q-inner-loading :showing="loading" />

    <div v-if="card" class="q-gutter-md">
      <template v-if="card.enabled">
        <div class="as-form-row">
          <q-input
            :model-value="card.endpoint_url || ''"
            class="as-field-lg"
            dense
            outlined
            readonly
            input-class="ar-mono"
            :label="$t('agentSettings.a2aEndpointUrl')"
            :hint="
              card.endpoint_url ? $t('agentSettings.a2aEndpointUrlHint') : $t('agentSettings.a2aEndpointUrlNoBase')
            "
          >
            <template v-if="card.endpoint_url" #append>
              <q-btn
                flat
                round
                dense
                icon="content_copy"
                :aria-label="$t('agentSettings.a2aCopyUrl')"
                @click="copyEndpointUrl"
              >
                <q-tooltip>{{ $t('agentSettings.a2aCopyUrl') }}</q-tooltip>
              </q-btn>
            </template>
          </q-input>
          <q-input
            :model-value="$t('agentSettings.a2aStreamingValue')"
            class="as-field-sm"
            dense
            outlined
            readonly
            :label="$t('agentSettings.a2aStreamingLabel')"
            :hint="$t('agentSettings.a2aStreamingHint')"
          />
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            icon="travel_explore"
            :label="$t('agentSettings.a2aDiscoverLink')"
            to="/a2a"
          />
        </div>
      </template>
      <div class="settings-subsection settings-subsection--flat">
        <div class="settings-subsection__title q-mb-sm">{{ $t('agentSettings.a2aCapabilitiesLabel') }}</div>
        <q-input
          :model-value="capabilityLines"
          class="as-field-xl"
          outlined
          type="textarea"
          rows="4"
          :hint="$t('agentSettings.a2aCapabilitiesHint')"
          @update:model-value="capabilityLines = String($event ?? '')"
        />
      </div>
      <div class="app-actions-bar app-actions-bar--start">
        <q-btn
          color="primary"
          unelevated
          no-caps
          icon="save"
          :label="$t('agentSettings.a2aSaveCard')"
          :loading="saving"
          :disable="!card"
          @click="saveEndpoint"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
// Container: approved — A2A endpoint Tab；内部调用 useAgentA2AEndpointTab。
import { useAgentA2AEndpointTab } from '../../features/agents/useAgentA2AEndpointTab';

const props = defineProps<{
  agentId: string;
}>();

// 禁止用 reactive() 包裹 composable 返回值：解构 reactive 对象会当场解包 ref，
// 丢失响应性（card 永远停留在初始 null，Tab 永久空白）。
const { loading, saving, card, capabilityLines, setCardEnabled, saveEndpoint, copyEndpointUrl } =
  useAgentA2AEndpointTab(() => props.agentId);
</script>
