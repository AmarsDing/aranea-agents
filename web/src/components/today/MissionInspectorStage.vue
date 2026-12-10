<template>
  <article class="tm-stage" :aria-label="headerTitle">
    <!-- ★ 实时执行拓扑 Graph 图：无论多 Agent 协同还是单 Agent 链路始终展示 ★ -->
    <MissionTopologyStrip
      v-if="selectionKind !== 'tool'"
      :mission="mission"
      :selection-kind="selectionKind"
      :selected-agent-id="activeAgent?.id ?? ''"
      :paused="paused"
      @select-task="emit('selectTask')"
      @select-agent="emit('selectAgent', $event)"
    />

    <!-- 检视头：左侧色条表达状态，呈现当前层级身份与返回路径 -->
    <header class="tm-stage__head" :class="`tm-stage__head--${headerStatus}`">
      <div class="tm-stage__identity">
        <template v-if="selectionKind === 'agent' && activeAgent">
          <img
            v-if="activeAgent.toolLogoSrc"
            :src="activeAgent.toolLogoSrc"
            :alt="activeAgent.displayName"
            class="tm-avatar-img"
          />
          <AgentAvatarQ
            v-else
            :icon="activeAgent.avatarIcon"
            :alt="activeAgent.displayName"
            size="28px"
            avatar-class="tm-avatar"
          />
        </template>

        <div class="tm-stage__titles">
          <div class="tm-stage__title-row">
            <h3 class="tm-stage__title" :class="{ 'today-mono': selectionKind === 'tool' }">
              {{ headerTitle }}
            </h3>
            <span class="tm-status-tag" :class="`tm-status-tag--${headerStatus}`">
              <span v-if="headerStatus === 'running' && !paused" class="tm-wave" aria-hidden="true">
                <i /><i /><i />
              </span>
              {{ headerStatusLabel }}
            </span>
          </div>
        </div>

        <div class="tm-stage__head-right">
          <span
            v-if="selectionKind === 'task' && dueText"
            class="today-mono tm-stage__time"
            :class="{ 'tm-stage__time--late': isOverdue }"
          >
            {{ dueText }}
          </span>
          <span v-else-if="selectionKind === 'task' && mission.createdAt" class="today-mono tm-stage__time">
            {{ formatTime(mission.createdAt) }}
          </span>

          <button
            v-if="selectionKind === 'tool'"
            type="button"
            class="tm-back-btn"
            @click="activeAgent && emit('selectAgent', activeAgent.id)"
          >
            ← {{ activeAgent?.displayName || t('today.mission.backToAgent') }}
          </button>
          <button v-else-if="selectionKind === 'agent'" type="button" class="tm-back-btn" @click="emit('selectTask')">
            ← {{ t('today.mission.backToTask') }}
          </button>
        </div>
      </div>
    </header>

    <!-- 中部可滚动执行区：怎么执行的 · 什么问题 · 怎么处理 · 各 Agent 态势 · 实时对话记录 -->
    <div ref="bodyEl" class="tm-stage__body">
      <p v-if="loadingTrace" class="tm-trace-loading" role="status" aria-live="polite">
        {{ t('today.mission.loadingTrace') }}
      </p>

      <!-- ══ 态 1：任务全景（执行溯源 + 问题诊断 + 处理指引 + 参战 Agent 执行情况） ══ -->
      <template v-if="selectionKind === 'task'">
        <section class="tm-diag" :class="`tm-diag--${mission.status}`">
          <!-- 1) 怎么执行的 -->
          <div class="tm-diag__row">
            <span class="tm-diag__k">{{ t('today.mission.howRanLabel') }}</span>
            <div class="tm-diag__chain">
              <span class="tm-chain-pill">{{ sourceLabelText }}</span>
              <span class="tm-chain-arrow" aria-hidden="true">→</span>
              <span class="tm-chain-pill">{{ engineLabelText }}</span>
              <span class="tm-chain-arrow" aria-hidden="true">→</span>
              <span class="tm-chain-pill today-mono">{{
                `${mission.agents.length} ${t('today.mission.agentsUnit')}`
              }}</span>
            </div>
          </div>

          <!-- 2) 什么问题 / 核心结论（已完成且无异常时不在顶部重复铺长文，完整回复统一展示在下方对话区） -->
          <div v-if="showIssueRow" class="tm-diag__row">
            <span class="tm-diag__k">{{ t('today.mission.issueLabel') }}</span>
            <div class="tm-diag__v">
              <div class="tm-diag__headline">
                <span v-if="mission.errorCode" class="tm-err-code today-mono" translate="no">
                  {{ mission.errorCode }}
                </span>
                <span class="tm-diag__summary tm-diag__summary--clamp">{{ mission.summary || mission.title }}</span>
              </div>
              <ul v-if="mission.reasons.length > 0" class="tm-diag__reasons">
                <li v-for="(reason, rIdx) in mission.reasons" :key="rIdx">{{ reason }}</li>
              </ul>
              <p v-if="mission.note" class="tm-diag__note">{{ mission.note }}</p>
            </div>
          </div>

          <!-- 3) 一键快捷处理动作（去除冗余说明段落，直接呈现操作） -->
          <div class="tm-diag__row tm-diag__row--fix">
            <span class="tm-diag__k tm-diag__k--accent">{{ t('today.mission.howFixLabel') }}</span>
            <div class="tm-diag__v">
              <div class="tm-quick-chips">
                <button
                  v-for="qp in quickPrompts"
                  :key="qp.key"
                  type="button"
                  class="tm-quick-chip"
                  :disabled="steerBusy"
                  @click="fireQuickPrompt(qp.text)"
                >
                  <q-icon name="chat_bubble_outline" size="13px" />
                  <span>{{ qp.text }}</span>
                </button>

                <button
                  v-if="pendingGateAgent"
                  type="button"
                  class="tm-quick-chip tm-quick-chip--accent"
                  :disabled="busy"
                  data-test="tm-approve-gate"
                  @click="emit('confirmGate', pendingGateAgent, 'approve')"
                >
                  <span>{{ `${t('today.mission.approveGate')} · ${pendingGateAgent.displayName}` }}</span>
                </button>

                <button
                  v-if="pendingGateAgent"
                  type="button"
                  class="tm-quick-chip"
                  :disabled="busy"
                  data-test="tm-deny-gate"
                  @click="emit('confirmGate', pendingGateAgent, 'deny')"
                >
                  <span>{{ t('today.mission.denyGate') }}</span>
                </button>

                <button
                  v-if="hasFailedAgent || mission.status === 'alert'"
                  type="button"
                  class="tm-quick-chip tm-quick-chip--accent"
                  :disabled="busy || steerBusy"
                  data-test="tm-retry-mission"
                  @click="mission.origin === 'sim' ? emit('retrySim', mission.id) : emit('retryMission', activeAgent)"
                >
                  <q-icon name="refresh" size="13px" />
                  <span>{{ t('today.mission.retryFailed') }}</span>
                </button>

                <button
                  v-if="mission.origin !== 'sim' && (hasFailedAgent || mission.status === 'alert')"
                  type="button"
                  class="tm-quick-chip"
                  :disabled="busy"
                  data-test="tm-reassign-mission"
                  @click="emit('reassignMission', activeAgent)"
                >
                  <q-icon name="swap_horiz" size="13px" />
                  <span>{{ t('today.mission.reassignBtn') }}</span>
                </button>

                <button
                  v-if="mission.origin !== 'sim'"
                  type="button"
                  class="tm-quick-chip"
                  :disabled="busy"
                  data-test="tm-open-chat-chip"
                  @click="emit('openChat', chatTargetAgent)"
                >
                  <q-icon name="open_in_new" size="12px" />
                  <span>{{ t('today.mission.continueInChat') }}</span>
                </button>

                <button
                  v-if="(mission.link || mission.delegatedRow) && mission.status === 'alert'"
                  type="button"
                  class="tm-quick-chip"
                  @click="emit('openDetail')"
                >
                  <span>{{
                    mission.delegatedRow ? t('today.inbox.openDetail') : t('today.mission.openSourceFix')
                  }}</span>
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- 各参战 Agent 执行情况 -->
        <section class="tm-wf-section">
          <header class="tm-sec-head">
            <span class="tm-sec-head__title">{{ t('today.mission.agentMatrixTitle') }}</span>
          </header>

          <div class="tm-wf-grid">
            <div v-for="ag in mission.agents" :key="ag.id" class="tm-wf-card" :class="`tm-wf-card--${ag.status}`">
              <div class="tm-wf-card__main" role="button" tabindex="0" @click="emit('selectAgent', ag.id)">
                <div class="tm-wf-card__top">
                  <img
                    v-if="ag.toolLogoSrc"
                    :src="ag.toolLogoSrc"
                    :alt="ag.displayName"
                    class="tm-avatar-img tm-avatar-img--sm"
                  />
                  <AgentAvatarQ
                    v-else
                    :icon="ag.avatarIcon"
                    :alt="ag.displayName"
                    size="24px"
                    avatar-class="tm-avatar"
                  />
                  <strong class="tm-wf-card__name">{{ ag.displayName }}</strong>
                  <span class="tm-role-pill">{{ t(`today.mission.roleTag.${ag.role}`) }}</span>
                  <span class="tm-wf-card__state today-mono" :class="`tm-text--${ag.status}`">
                    {{ agentStatusLabel(ag) }}
                  </span>
                </div>

                <p class="tm-wf-card__desc">
                  {{ ag.activity || t(`today.mission.defaultAct.${ag.status}`) }}
                </p>

                <svg class="tm-wf-card__bar" viewBox="0 0 100 3" preserveAspectRatio="none" aria-hidden="true">
                  <rect width="100" height="3" rx="1.5" class="tm-bar-bg" />
                  <rect :width="Math.max(8, ag.progressPct)" height="3" rx="1.5" :class="`tm-bar-fill--${ag.status}`" />
                </svg>
              </div>

              <div class="tm-wf-card__foot">
                <div class="tm-wf-card__actions">
                  <button
                    type="button"
                    class="tm-card-link"
                    data-test="tm-inline-ask"
                    @click="focusChatForAgent(ag)"
                  >
                    <q-icon name="edit_note" size="13px" />
                    <span>{{ t('today.mission.inlineAskBtn') }}</span>
                  </button>
                  <button
                    type="button"
                    class="tm-card-link tm-card-link--chat"
                    data-test="tm-open-chat"
                    @click="emit('openChat', ag)"
                  >
                    <q-icon name="chat_bubble_outline" size="12px" />
                    <span>{{ t('today.mission.talkBtn') }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </section>
      </template>

      <!-- ══ 态 2：单个 Agent 执行深钻（推理结论 + 工具瀑布流 + 终端实时尾部） ══ -->
      <template v-else-if="selectionKind === 'agent' && activeAgent">
        <section v-if="activeAgent.reasoning" class="tm-cot">
          <p class="tm-cot__body">{{ activeAgent.reasoning }}</p>
        </section>

        <div v-if="activeAgent.tools.length > 0" class="tm-steps">
          <div v-for="span in activeAgent.tools" :key="span.id" class="tm-step" :class="`tm-step--${span.status}`">
            <button
              type="button"
              class="tm-step__head"
              :data-mission-node="`tool:${mission.id}:${activeAgent.id}:${span.id}`"
              @click="emit('selectTool', activeAgent.id, span.id)"
            >
              <span class="tm-step__name today-mono" translate="no">{{ span.name }}</span>
              <span class="tm-step__kind" translate="no">{{ span.kind.toUpperCase() }}</span>
              <span class="tm-step__spacer" />
              <svg class="tm-step__wf" viewBox="0 0 64 5" aria-hidden="true">
                <rect width="64" height="5" rx="2.5" class="tm-bar-bg" />
                <rect
                  :width="waterfallWidth(span.durationMs)"
                  height="5"
                  rx="2.5"
                  :class="`tm-bar-fill--${span.status}`"
                />
              </svg>
              <span class="tm-step__dur today-mono" :class="`tm-text--${span.status}`">
                {{ formatSpanDuration(span) }} ▸
              </span>
            </button>
            <div v-if="span.outputText && span.status !== 'ok'" class="tm-step__preview today-mono">
              {{ span.outputText }}
            </div>
          </div>
        </div>

        <section v-if="activeAgent.streamLines.length > 0" class="tm-terminal">
          <header class="tm-terminal__head">
            <span>{{ t('today.mission.liveTailTitle') }}</span>
            <button
              type="button"
              class="tm-copy-btn today-mono"
              @click="copyText('tail', activeAgent.streamLines.join('\n'))"
            >
              {{ copiedKey === 'tail' ? t('today.mission.copied') : t('today.mission.copy') }}
            </button>
          </header>
          <pre class="tm-terminal__pre today-mono">{{ activeAgent.streamLines.join('\n') }}<span
            v-if="activeAgent.status === 'running' && !paused"
            class="tm-cursor"
            aria-hidden="true"
          /></pre>
        </section>

        <p
          v-if="!activeAgent.reasoning && activeAgent.tools.length === 0 && activeAgent.streamLines.length === 0"
          class="today-empty"
        >
          {{ t('today.mission.noToolSpans') }}
        </p>
      </template>

      <!-- ══ 态 3：单工具调用入参 JSON 与输出详情 ══ -->
      <template v-else-if="selectionKind === 'tool' && activeTool">
        <section v-if="activeTool.inputJson" class="tm-terminal">
          <header class="tm-terminal__head">
            <span translate="no">IN · {{ t('today.mission.spanInput') }}</span>
            <button type="button" class="tm-copy-btn today-mono" @click="copyText('in', activeTool.inputJson)">
              {{ copiedKey === 'in' ? t('today.mission.copied') : t('today.mission.copy') }}
            </button>
          </header>
          <pre class="tm-terminal__pre today-mono" translate="no">{{ activeTool.inputJson }}</pre>
        </section>

        <section class="tm-terminal">
          <header class="tm-terminal__head">
            <span translate="no">OUT · {{ t('today.mission.spanOutput') }}</span>
            <button type="button" class="tm-copy-btn today-mono" @click="copyText('out', activeTool.outputText)">
              {{ copiedKey === 'out' ? t('today.mission.copied') : t('today.mission.copy') }}
            </button>
          </header>
          <pre class="tm-terminal__pre today-mono">{{ activeTool.outputText || '—' }}<span
            v-if="activeTool.status === 'running' && !paused"
            class="tm-cursor"
            aria-hidden="true"
          /></pre>
        </section>
      </template>

      <!-- ★ 实时内嵌对话与执行过程轨迹区（Antigravity / DSH 风格可折叠步骤箱 + Markdown 回复气泡） ★ -->
      <section
        v-if="selectionKind !== 'tool' && (activeChatTurns.length > 0 || activeProcessTools.length > 0)"
        class="tm-chat-thread"
      >
        <header class="tm-sec-head">
          <span class="tm-sec-head__title">
            {{ `${t('today.mission.chatThreadTitle')} · ${chatTargetAgent?.displayName ?? ''}` }}
          </span>
          <button
            v-if="mission.origin !== 'sim'"
            type="button"
            class="today-link tm-link-btn"
            @click="emit('openChat', chatTargetAgent)"
          >
            {{ t('today.mission.openFullChat') }}
          </button>
        </header>

        <div class="tm-chat-list">
          <template v-for="(turn, tIdx) in activeChatTurns" :key="turn.id">
            <div class="tm-bubble" :class="`tm-bubble--${turn.role}`">
              <div class="tm-bubble__meta">
                <strong>{{ turn.role === 'user' ? 'Me' : turn.speaker }}</strong>
              </div>
              <p v-if="turn.pending" class="tm-bubble__text">{{ t('today.mission.thinking') }}</p>
              <p v-else-if="turn.role === 'user'" class="tm-bubble__text">{{ turn.content }}</p>
              <!-- eslint-disable-next-line vue/no-v-html -- sanitized via DOMPurify in renderChatMarkdown -->
              <div
                v-else
                class="tm-bubble__md chat-message-prose"
                v-html="renderBubbleMarkdown(turn.content)"
              />
            </div>

            <!-- 执行过程收纳在首条用户提问与最终回复之间，默认折叠、展开后内部限高滚动 -->
            <div
              v-if="tIdx === 0 && turn.role === 'user' && activeProcessTools.length > 0"
              class="tm-chat-proc"
              :class="{ 'tm-chat-proc--live': isTargetRunning }"
            >
              <button
                type="button"
                class="tm-chat-proc__bar"
                :aria-expanded="chatProcOpen"
                data-test="tm-chat-proc-toggle"
                @click="chatProcOpen = !chatProcOpen"
              >
                <span v-if="isTargetRunning" class="tm-chat-proc__spin" aria-hidden="true" />
                <q-icon
                  v-else
                  name="check_circle_outline"
                  size="14px"
                  class="tm-chat-proc__ico"
                  aria-hidden="true"
                />
                <span class="tm-chat-proc__title">
                  {{
                    isTargetRunning
                      ? `${t('today.mission.procRunning')} · ${activeProcessTools[activeProcessTools.length - 1]?.name ?? ''}`
                      : t('today.mission.procDone')
                  }}
                </span>
                <span class="tm-chat-proc__badge today-mono">
                  {{ t('today.mission.stepsCount', { n: activeProcessTools.length }) }}
                </span>
                <span class="tm-chat-proc__chev">
                  {{ chatProcOpen ? t('today.mission.procCollapse') : t('today.mission.procExpand') }}
                  <q-icon :name="chatProcOpen ? 'expand_less' : 'expand_more'" size="15px" />
                </span>
              </button>
              <ul v-if="chatProcOpen" class="tm-chat-proc__list">
                <li
                  v-for="sp in activeProcessTools"
                  :key="sp.id"
                  class="tm-chat-proc__item"
                  @click="chatTargetAgent && emit('selectTool', chatTargetAgent.id, sp.id)"
                >
                  <span class="tm-chat-proc__kind today-mono" translate="no">{{ sp.kind.toUpperCase() }}</span>
                  <span class="tm-chat-proc__name today-mono" translate="no">{{ sp.name }}</span>
                  <span class="tm-chat-proc__dur today-mono" :class="`tm-text--${sp.status}`">
                    {{ formatSpanDuration(sp) }}
                  </span>
                </li>
              </ul>
            </div>
          </template>

          <!-- 无用户气泡但已有执行步骤时（如定时巡检/后台子 Agent），同样在聊天框展示折叠执行过程 -->
          <div
            v-if="(activeChatTurns.length === 0 || activeChatTurns[0]?.role !== 'user') && activeProcessTools.length > 0"
            class="tm-chat-proc"
            :class="{ 'tm-chat-proc--live': isTargetRunning }"
          >
            <button
              type="button"
              class="tm-chat-proc__bar"
              :aria-expanded="chatProcOpen"
              data-test="tm-chat-proc-toggle"
              @click="chatProcOpen = !chatProcOpen"
            >
              <span v-if="isTargetRunning" class="tm-chat-proc__spin" aria-hidden="true" />
              <q-icon v-else name="check_circle_outline" size="14px" class="tm-chat-proc__ico" aria-hidden="true" />
              <span class="tm-chat-proc__title">
                {{ isTargetRunning ? t('today.mission.procRunning') : t('today.mission.procDone') }}
              </span>
              <span class="tm-chat-proc__badge today-mono">
                {{ t('today.mission.stepsCount', { n: activeProcessTools.length }) }}
              </span>
              <span class="tm-chat-proc__chev">
                {{ chatProcOpen ? t('today.mission.procCollapse') : t('today.mission.procExpand') }}
                <q-icon :name="chatProcOpen ? 'expand_less' : 'expand_more'" size="15px" />
              </span>
            </button>
            <ul v-if="chatProcOpen" class="tm-chat-proc__list">
              <li
                v-for="sp in activeProcessTools"
                :key="sp.id"
                class="tm-chat-proc__item"
                @click="chatTargetAgent && emit('selectTool', chatTargetAgent.id, sp.id)"
              >
                <span class="tm-chat-proc__kind today-mono" translate="no">{{ sp.kind.toUpperCase() }}</span>
                <span class="tm-chat-proc__name today-mono" translate="no">{{ sp.name }}</span>
                <span class="tm-chat-proc__dur today-mono" :class="`tm-text--${sp.status}`">
                  {{ formatSpanDuration(sp) }}
                </span>
              </li>
            </ul>
          </div>
        </div>
      </section>
    </div>

    <!-- 驳回理由弹层条 -->
    <form v-if="rejecting" class="tm-inline-drawer tm-inline-drawer--col" @submit.prevent="submitReject">
      <q-input
        ref="noteEl"
        v-model="rejectNote"
        type="textarea"
        autogrow
        outlined
        dense
        :label="t('today.inbox.rejectNote')"
        :error="noteMissing"
        :error-message="t('today.inbox.rejectNoteRequired')"
        @keydown.esc.stop="cancelReject"
      />
      <div class="tm-reject-btns">
        <q-btn
          type="submit"
          unelevated
          dense
          no-caps
          color="negative"
          :label="t('today.inbox.confirmReject')"
          :loading="busy"
        />
        <q-btn flat dense no-caps :label="t('today.inbox.cancel')" :disable="busy" @click="cancelReject" />
      </div>
    </form>

    <!-- ★ 常驻中间对话栏：随时点选任意参战 Agent 发话追问、纠偏或派活 ★ -->
    <form v-if="chatTargetAgent" class="tm-chat-bar" @submit.prevent="submitSteer">
      <button type="button" class="tm-chat-target" :aria-label="t('today.mission.chatTargetTip')">
        <img
          v-if="chatTargetAgent.toolLogoSrc"
          :src="chatTargetAgent.toolLogoSrc"
          :alt="chatTargetAgent.displayName"
          class="tm-chat-target__img"
        />
        <AgentAvatarQ v-else :icon="chatTargetAgent.avatarIcon" :alt="chatTargetAgent.displayName" size="18px" />
        <span class="tm-chat-target__name">{{ chatTargetAgent.displayName }}</span>
        <span v-if="mission.agents.length > 1" class="today-mono">▾</span>
        <q-tooltip v-if="!openPop">{{ t('today.mission.chatTargetTip') }}</q-tooltip>
        <q-menu
          :disable="mission.agents.length <= 1"
          anchor="top left"
          self="bottom left"
          :offset="[0, 6]"
          @before-show="openPop = 'target'"
          @hide="onPopHide('target')"
        >
          <div v-if="openPop === 'target'" class="tm-target-menu">
            <button
              v-for="ag in mission.agents"
              :key="ag.id"
              v-close-popup
              type="button"
              class="tm-target-menu__item"
              :class="{ 'tm-target-menu__item--active': ag.id === chatTargetAgent.id }"
              @click="chatAgentOverrideId = ag.id"
            >
              <img v-if="ag.toolLogoSrc" :src="ag.toolLogoSrc" :alt="ag.displayName" class="tm-chat-target__img" />
              <AgentAvatarQ v-else :icon="ag.avatarIcon" :alt="ag.displayName" size="20px" />
              <span>{{ ag.displayName }}</span>
              <span class="tm-target-menu__st today-mono" :class="`tm-text--${ag.status}`">
                {{ agentStatusLabel(ag) }}
              </span>
            </button>
          </div>
        </q-menu>
      </button>

      <input
        ref="steerInputEl"
        v-model="steerText"
        type="text"
        class="tm-chat-bar__input"
        :placeholder="t('today.mission.steerPlaceholder', { name: chatTargetAgent.displayName })"
      />

      <button
        v-if="isMissionRunning"
        type="button"
        class="tm-stop-btn"
        data-test="tm-stop-mission"
        :disabled="busy"
        :aria-label="t('today.mission.stopRun')"
        @click="emit('stopMission', chatTargetAgent)"
      >
        <q-icon name="stop" size="15px" />
        <span>{{ t('today.mission.stopRun') }}</span>
        <q-tooltip>{{ t('today.mission.stopRun') }}</q-tooltip>
      </button>

      <button
        type="submit"
        class="tm-send-btn"
        :disabled="steerBusy || !steerText.trim()"
        :aria-busy="steerBusy"
        :aria-label="t('today.mission.steerSend')"
      >
        <q-spinner-dots v-if="steerBusy" size="14px" />
        <q-icon v-else name="send" size="15px" />
        <q-tooltip>{{ t('today.mission.steerSend') }}</q-tooltip>
      </button>
    </form>

    <!-- ★ 仿 Antigravity 底部状态与纯图标动作一体栏（单行对齐） ★ -->
    <footer class="tm-stage__foot">
      <div class="tm-telemetry">
        <button type="button" class="tm-gauge-chip" :aria-label="t('today.mission.hudContext')">
          <svg class="tm-gauge-chip__ring" viewBox="0 0 18 18" aria-hidden="true">
            <circle cx="9" cy="9" r="6.5" class="tm-ring-track" />
            <circle cx="9" cy="9" r="6.5" class="tm-ring-arc" :stroke-dasharray="`${contextRingDash} 41`" />
          </svg>
          <span class="today-mono">{{ contextShortLabel }}</span>
          <q-tooltip v-if="!openPop">{{ t('today.mission.hudContextTip') }}</q-tooltip>
          <q-menu
            anchor="top left"
            self="bottom left"
            :offset="[0, 8]"
            class="tm-pop-card"
            @before-show="openPop = 'ctx'"
            @hide="onPopHide('ctx')"
          >
            <div v-if="openPop === 'ctx'" class="tm-pop">
              <div class="tm-pop__title">{{ t('today.mission.hudContext') }}</div>
              <div class="tm-pop__hero today-mono" translate="no">{{ contextFullLabel }}</div>
              <svg class="tm-pop__bar" viewBox="0 0 160 6" preserveAspectRatio="none" aria-hidden="true">
                <rect width="160" height="6" rx="3" class="tm-bar-bg" />
                <rect
                  :width="Math.round((contextRatioNum || 0.04) * 160)"
                  height="6"
                  rx="3"
                  class="tm-bar-fill--running"
                />
              </svg>
              <div class="tm-pop__sub">{{ contextSubHint }}</div>
            </div>
          </q-menu>
        </button>

        <button type="button" class="tm-gauge-chip" :aria-label="t('today.mission.hudModel')">
          <q-icon name="memory" size="14px" class="tm-gauge-chip__icon tm-gauge-chip__icon--ai" />
          <span class="tm-gauge-chip__model today-mono" translate="no">{{ modelShortLabel }}</span>
          <q-tooltip v-if="!openPop">{{ t('today.mission.hudModelTip') }}</q-tooltip>
          <q-menu
            anchor="top left"
            self="bottom left"
            :offset="[0, 8]"
            class="tm-pop-card"
            @before-show="openPop = 'model'"
            @hide="onPopHide('model')"
          >
            <div v-if="openPop === 'model'" class="tm-pop">
              <div class="tm-pop__title">{{ t('today.mission.hudModel') }}</div>
              <div class="tm-pop__hero today-mono" translate="no">{{ activeAgent?.model || '—' }}</div>
              <div v-if="mission.writerMode" class="tm-pop__row">
                <span>{{ t('today.mission.popMode') }}</span>
                <strong>{{ t(`today.mission.writer.${mission.writerMode}`) }}</strong>
              </div>
              <div v-if="activeAgent" class="tm-pop__row">
                <span>{{ t('today.mission.agentsUnit') }}</span>
                <strong>{{ activeAgent.displayName }}</strong>
              </div>
            </div>
          </q-menu>
        </button>

        <button type="button" class="tm-gauge-chip" :aria-label="t('today.mission.hudCost')">
          <q-icon name="bolt" size="14px" class="tm-gauge-chip__icon tm-gauge-chip__icon--run" />
          <span class="today-mono" translate="no">{{ costOrStepsShort }}</span>
          <q-tooltip v-if="!openPop">{{ t('today.mission.hudCostTip') }}</q-tooltip>
          <q-menu
            anchor="top left"
            self="bottom left"
            :offset="[0, 8]"
            class="tm-pop-card"
            @before-show="openPop = 'cost'"
            @hide="onPopHide('cost')"
          >
            <div v-if="openPop === 'cost'" class="tm-pop">
              <div class="tm-pop__title">{{ t('today.mission.hudCost') }}</div>
              <div class="tm-pop__hero today-mono" translate="no">
                {{ formatCost(activeAgent?.costMicroUsd ?? null) }}
              </div>
              <div class="tm-pop__row">
                <span>{{ t('today.mission.popCalls') }}</span>
                <strong class="today-mono">{{ activeAgent?.callsToday ?? '—' }}</strong>
              </div>
              <div class="tm-pop__row">
                <span>{{ t('today.mission.popTools') }}</span>
                <strong class="today-mono">{{ activeAgent?.tools.length ?? 0 }}</strong>
              </div>
            </div>
          </q-menu>
        </button>
      </div>

      <div class="tm-icon-actions">
        <button
          v-if="isMissionRunning"
          type="button"
          class="tm-icon-btn tm-icon-btn--danger"
          data-test="tm-stop-icon"
          :disabled="busy"
          :aria-label="t('today.mission.stopRun')"
          @click="emit('stopMission', chatTargetAgent)"
        >
          <q-icon name="stop" size="16px" />
          <q-tooltip>{{ t('today.mission.stopRun') }}</q-tooltip>
        </button>

        <button
          v-if="hasFailedAgent || mission.status === 'alert'"
          type="button"
          class="tm-icon-btn"
          :disabled="busy || steerBusy"
          :aria-label="t('today.mission.retryFailed')"
          @click="mission.origin === 'sim' ? emit('retrySim', mission.id) : emit('retryMission', activeAgent)"
        >
          <q-icon name="refresh" size="16px" />
          <q-tooltip>{{ t('today.mission.retryFailed') }}</q-tooltip>
        </button>

        <button
          v-if="mission.origin !== 'sim'"
          type="button"
          class="tm-icon-btn"
          :disabled="busy"
          :aria-label="t('today.mission.continueInChat')"
          @click="emit('openChat', chatTargetAgent)"
        >
          <q-icon name="chat_bubble_outline" size="15px" />
          <q-tooltip>{{ t('today.mission.continueInChat') }}</q-tooltip>
        </button>

        <button
          v-if="batchCount > 1 && mission.inboxRow"
          type="button"
          class="tm-icon-btn"
          :disabled="busy"
          :aria-label="t('today.inbox.batchApprove', { n: batchCount })"
          @click="emit('batch', mission.inboxRow.source)"
        >
          <q-icon name="done_all" size="16px" />
          <q-tooltip>{{ t('today.inbox.batchApprove', { n: batchCount }) }}</q-tooltip>
        </button>

        <button
          v-if="canReject"
          type="button"
          class="tm-icon-btn tm-icon-btn--danger"
          :disabled="busy"
          :aria-label="t('today.action.reject')"
          @click="openReject"
        >
          <q-icon name="close" size="16px" />
          <q-tooltip>{{ t('today.action.reject') }}</q-tooltip>
        </button>

        <button
          v-else-if="pendingGateAgent"
          type="button"
          class="tm-icon-btn tm-icon-btn--danger"
          :disabled="busy"
          :aria-label="t('today.mission.denyGate')"
          @click="emit('confirmGate', pendingGateAgent, 'deny')"
        >
          <q-icon name="close" size="16px" />
          <q-tooltip>{{ `${t('today.mission.denyGate')} · ${pendingGateAgent.displayName}` }}</q-tooltip>
        </button>

        <button
          v-if="inboxPrimary"
          type="button"
          class="tm-icon-btn tm-icon-btn--primary"
          :disabled="busy"
          :aria-label="t(`today.action.${inboxPrimary}`)"
          @click="emit('decide', inboxPrimary, '')"
        >
          <q-icon name="check" size="17px" />
          <q-tooltip>{{ t(`today.action.${inboxPrimary}`) }}</q-tooltip>
        </button>

        <button
          v-else-if="pendingGateAgent"
          type="button"
          class="tm-icon-btn tm-icon-btn--primary"
          :disabled="busy"
          :aria-label="t('today.mission.approveGate')"
          @click="emit('confirmGate', pendingGateAgent, 'approve')"
        >
          <q-icon name="check" size="17px" />
          <q-tooltip>{{ `${t('today.mission.approveGate')} · ${pendingGateAgent.displayName}` }}</q-tooltip>
        </button>

        <button
          v-else-if="
            (mission.delegatedRow?.officeTaskId || mission.delegatedRow?.codingTaskId) &&
            mission.delegatedRow.state !== 'running'
          "
          type="button"
          class="tm-icon-btn tm-icon-btn--primary"
          :disabled="busy"
          :aria-label="t(mission.delegatedRow.state === 'review' ? 'today.delegated.accept' : 'today.delegated.drop')"
          @click="emit('acceptDelegated', mission.delegatedRow)"
        >
          <q-icon name="task_alt" size="17px" />
          <q-tooltip>{{
            t(mission.delegatedRow.state === 'review' ? 'today.delegated.accept' : 'today.delegated.drop')
          }}</q-tooltip>
        </button>

        <button
          v-if="mission.link || mission.delegatedRow"
          type="button"
          class="tm-icon-btn"
          data-test="tm-open-detail"
          :aria-label="t('today.inbox.openDetail')"
          @click="emit('openDetail')"
        >
          <q-icon name="open_in_new" size="15px" />
          <q-tooltip>{{ t('today.inbox.openDetail') }}</q-tooltip>
        </button>
      </div>
    </footer>
  </article>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import { renderChatMarkdown } from '../../features/chat/chatMessageMarkdown';
import { clock, dayBounds, primaryAction, type DelegatedRow } from '../../features/today/logic';
import type {
  InboxAction,
  MissionAgentNode,
  MissionItem,
  MissionStatus,
  MissionToolSpan,
} from '../../features/today/liveMission';
import { formatUsdCompact } from '../../features/usage/moneyFormat';
import MissionTopologyStrip from './MissionTopologyStrip.vue';

const props = defineProps<{
  mission: MissionItem;
  selectionKind: 'task' | 'agent' | 'tool';
  selectedAgentId: string;
  selectedToolId: string;
  busy: boolean;
  steerBusy: boolean;
  loadingTrace: boolean;
  batchCount: number;
  paused: boolean;
}>();

const emit = defineEmits<{
  selectTask: [];
  selectAgent: [agentId: string];
  selectTool: [agentId: string, toolId: string];
  decide: [action: InboxAction, note: string];
  batch: [source: string];
  acceptDelegated: [row: DelegatedRow];
  steer: [agent: MissionAgentNode, text: string, done?: (ok: boolean) => void];
  retrySim: [missionId: string];
  retryMission: [agent: MissionAgentNode | null];
  stopMission: [agent: MissionAgentNode | null];
  reassignMission: [agent: MissionAgentNode | null];
  openChat: [agent: MissionAgentNode | null];
  openDetail: [];
  confirmGate: [agent: MissionAgentNode, decision: 'approve' | 'deny'];
}>();

const { t, te } = useI18n();

const bodyEl = ref<HTMLElement | null>(null);
const draftsByTarget = reactive<Record<string, string>>({});
const steerInputEl = ref<HTMLInputElement | null>(null);
const chatAgentOverrideId = ref('');
const rejecting = ref(false);
const rejectNote = ref('');
const noteMissing = ref(false);
const copiedKey = ref('');
const chatProcOpen = ref(false);
const openPop = ref<'' | 'ctx' | 'model' | 'cost' | 'target'>('');
const noteEl = ref<{ focus: () => void } | null>(null);

function onPopHide(kind: 'ctx' | 'model' | 'cost' | 'target') {
  if (openPop.value === kind) openPop.value = '';
}

watch([() => props.mission.id, () => props.selectedAgentId], ([missionId, agentId], [prevMissionId]) => {
  if (missionId !== prevMissionId) {
    rejecting.value = false;
    rejectNote.value = '';
    noteMissing.value = false;
    chatProcOpen.value = false;
    chatAgentOverrideId.value = agentId || '';
    return;
  }
  if (agentId) chatAgentOverrideId.value = agentId;
});

const activeAgent = computed<MissionAgentNode | null>(
  () => props.mission.agents.find((a) => a.id === props.selectedAgentId) ?? props.mission.agents[0] ?? null,
);

const chatTargetAgent = computed<MissionAgentNode | null>(() => {
  if (chatAgentOverrideId.value) {
    const hit = props.mission.agents.find((a) => a.id === chatAgentOverrideId.value);
    if (hit) return hit;
  }
  return activeAgent.value;
});

const activeChatTurns = computed(() => chatTargetAgent.value?.messages ?? []);
const activeProcessTools = computed(() => chatTargetAgent.value?.tools ?? []);
const isTargetRunning = computed(() => chatTargetAgent.value?.status === 'running');
const isMissionRunning = computed(
  () => props.mission.status === 'running' || props.mission.agents.some((a) => a.status === 'running'),
);
const showIssueRow = computed(() => {
  if (props.mission.status === 'ok' && !props.mission.errorCode && props.mission.reasons.length === 0) {
    return false;
  }
  return true;
});

function renderBubbleMarkdown(raw: string): string {
  return renderChatMarkdown(raw || '');
}

const draftSlotKey = computed(() => `${props.mission.id}::${chatTargetAgent.value?.id ?? 'default'}`);
const steerText = computed({
  get: () => draftsByTarget[draftSlotKey.value] ?? '',
  set: (val: string) => {
    draftsByTarget[draftSlotKey.value] = val;
  },
});

watch(
  () => activeChatTurns.value.length,
  (len, prevLen) => {
    if (len > (prevLen ?? 0)) {
      void nextTick(() => {
        if (bodyEl.value) {
          bodyEl.value.scrollTop = bodyEl.value.scrollHeight;
        }
      });
    }
  },
);

watch(
  () => activeChatTurns.value.length,
  (len, prev) => {
    if (len > (prev ?? 0)) {
      void nextTick(() => {
        if (bodyEl.value) bodyEl.value.scrollTop = bodyEl.value.scrollHeight;
      });
    }
  },
);

const activeTool = computed<MissionToolSpan | null>(() => {
  const ag = activeAgent.value;
  if (!ag) return null;
  return ag.tools.find((tl) => tl.id === props.selectedToolId) ?? ag.tools[0] ?? null;
});

const headerStatus = computed<MissionStatus>(() => {
  if (props.selectionKind === 'tool' && activeTool.value) return activeTool.value.status;
  if (props.selectionKind === 'agent' && activeAgent.value) return activeAgent.value.status;
  return props.mission.status;
});

const headerTitle = computed(() => {
  if (props.selectionKind === 'tool' && activeTool.value) return activeTool.value.name;
  if (props.selectionKind === 'agent' && activeAgent.value) return activeAgent.value.displayName;
  return props.mission.title;
});

const headerStatusLabel = computed(() => {
  if (props.selectionKind === 'tool' && activeTool.value) return formatSpanDuration(activeTool.value);
  if (props.selectionKind === 'agent' && activeAgent.value) return agentStatusLabel(activeAgent.value);
  return t(`today.mission.status.${headerStatus.value}`);
});

const sourceLabelText = computed(() => {
  const key = `today.source.${props.mission.source}`;
  if (te(key)) return t(key);
  return props.mission.origin === 'delegated' ? t('today.mission.triggerDelegated') : t('today.mission.triggerAuto');
});

const engineLabelText = computed(() => {
  if (props.mission.source === 'coding_task') return 'ACP CLI';
  if (props.mission.writerMode === 'rule' || props.mission.source === 'cron_failure') {
    return t('today.mission.writer.rule');
  }
  return t('today.mission.writer.model');
});

const quickPrompts = computed(() => {
  const k = props.mission.diagnosisKind;
  if (k === 'cron_missing_org') {
    return [
      { key: 'patrol', text: t('today.mission.quickAsk.manualPatrol') },
      { key: 'diag', text: t('today.mission.quickAsk.diagnoseAndRetry') },
    ];
  }
  if (k === 'cron_failed') {
    return [
      { key: 'diag', text: t('today.mission.quickAsk.diagnoseAndRetry') },
      { key: 'prog', text: t('today.mission.quickAsk.reportProgress') },
    ];
  }
  if (k === 'gm_briefing_alert' || k === 'gm_briefing') {
    return [
      { key: 'diag', text: t('today.mission.quickAsk.diagnoseAndRetry') },
      { key: 'idle', text: t('today.mission.quickAsk.dispatchIdleDepts') },
    ];
  }
  return [{ key: 'prog', text: t('today.mission.quickAsk.reportProgress') }];
});

const isOverdue = computed(() => Boolean(props.mission.dueAt) && new Date(props.mission.dueAt).getTime() < Date.now());

const dueText = computed(() => {
  if (!props.mission.dueAt) return '';
  if (isOverdue.value) return t('today.inbox.overdue');
  const due = new Date(props.mission.dueAt);
  const today = due.getTime() < dayBounds(new Date()).end.getTime();
  return t('today.inbox.due', { time: today ? clock(props.mission.dueAt) : formatTime(props.mission.dueAt) });
});

const contextRatioNum = computed(() => {
  const ag = activeAgent.value;
  if (!ag) return null;
  if (ag.contextRatio !== null) return Math.min(1, Math.max(0, ag.contextRatio));
  if (ag.contextUsedTokens && ag.contextMaxTokens) {
    return Math.min(1, ag.contextUsedTokens / ag.contextMaxTokens);
  }
  return null;
});

const contextRingDash = computed(() => {
  if (contextRatioNum.value === null) return 0;
  return Math.round(Math.max(0.08, contextRatioNum.value) * 41);
});

const contextShortLabel = computed(() => {
  if (contextRatioNum.value !== null) return `${Math.round(contextRatioNum.value * 100)}%`;
  const max = activeAgent.value?.contextMaxTokens;
  if (max && max > 0) return `${Math.round(max / 1000)}k`;
  return '—';
});

const contextFullLabel = computed(() => {
  const ag = activeAgent.value;
  if (!ag) return '—';
  if (ag.contextUsedTokens && ag.contextMaxTokens) {
    return `${Math.round(ag.contextUsedTokens / 1000)}k / ${Math.round(ag.contextMaxTokens / 1000)}k`;
  }
  if (contextRatioNum.value !== null) return `${Math.round(contextRatioNum.value * 100)}%`;
  if (ag.contextMaxTokens) return `0 / ${Math.round(ag.contextMaxTokens / 1000)}k`;
  return '—';
});

const contextSubHint = computed(() =>
  contextRatioNum.value !== null ? t('today.mission.popContextActive') : t('today.mission.popContextIdle'),
);

const modelShortLabel = computed(() => {
  const raw = activeAgent.value?.model;
  if (raw && raw !== '—') {
    return raw.length > 14 ? `${raw.slice(0, 13)}…` : raw;
  }
  if (props.mission.writerMode) return t(`today.mission.writerShort.${props.mission.writerMode}`);
  return '—';
});

const totalMissionCostMicro = computed(() => {
  let sum = 0;
  for (const ag of props.mission.agents) {
    if (ag.costMicroUsd && ag.costMicroUsd > 0) sum += ag.costMicroUsd;
  }
  return sum > 0 ? sum : null;
});

const costOrStepsShort = computed(() => {
  if (props.selectionKind === 'task' && props.mission.agents.length > 1 && totalMissionCostMicro.value) {
    return formatUsdCompact(totalMissionCostMicro.value);
  }
  const ag = activeAgent.value;
  if (ag?.costMicroUsd && ag.costMicroUsd > 0) return formatUsdCompact(ag.costMicroUsd);
  if (ag?.callsToday && ag.callsToday > 0) return `${ag.callsToday}`;
  if (ag && ag.tools.length > 0) return `${ag.tools.length}`;
  return '—';
});

function hasPendingGate(ag: MissionAgentNode): boolean {
  if (ag.pendingApprovalId) return true;
  return ag.status === 'watch' && ag.tools.some((tl) => tl.kind === 'gate' && tl.status === 'watch');
}

const pendingGateAgent = computed<MissionAgentNode | null>(() => {
  if (props.selectionKind === 'agent' && activeAgent.value && hasPendingGate(activeAgent.value)) {
    return activeAgent.value;
  }
  return props.mission.agents.find((a) => hasPendingGate(a)) ?? null;
});

const inboxPrimary = computed<InboxAction | ''>(() =>
  props.mission.inboxRow ? primaryAction(props.mission.inboxRow) : '',
);

const canReject = computed(() => Boolean(props.mission.inboxRow?.actions.includes('reject')));
const hasFailedAgent = computed(() => props.mission.agents.some((a) => a.status === 'alert'));

function agentStatusLabel(ag: MissionAgentNode): string {
  if (ag.status === 'running' && ag.tokensPerSec !== null) {
    return `${ag.tokensPerSec} tok/s`;
  }
  return t(`today.mission.status.${ag.status}`);
}

function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${clock(iso)}`;
}

function formatSpanDuration(span: MissionToolSpan): string {
  if (span.durationMs !== null && span.durationMs > 0) {
    return span.durationMs >= 1000 ? `${(span.durationMs / 1000).toFixed(2)}s` : `${span.durationMs}ms`;
  }
  return t(`today.mission.status.${span.status}`);
}

function waterfallWidth(durationMs: number | null): number {
  if (!durationMs || durationMs <= 0) return 20;
  return Math.min(64, Math.max(10, Math.round(Math.log10(durationMs + 10) * 16)));
}

function formatCost(costMicroUsd: number | null): string {
  if (costMicroUsd === null || costMicroUsd <= 0) return '—';
  return formatUsdCompact(costMicroUsd);
}

function copyText(key: string, text: string) {
  if (!text) return;
  navigator.clipboard?.writeText(text).catch(() => {});
  copiedKey.value = key;
  setTimeout(() => {
    if (copiedKey.value === key) copiedKey.value = '';
  }, 1500);
}

function focusChatForAgent(agent: MissionAgentNode) {
  chatAgentOverrideId.value = agent.id;
  void nextTick(() => steerInputEl.value?.focus());
}

function fireQuickPrompt(text: string) {
  const target = chatTargetAgent.value;
  if (!target || props.steerBusy) return;
  emit('steer', target, text);
}

function submitSteer() {
  const val = steerText.value.trim();
  const target = chatTargetAgent.value;
  if (!val || !target || props.steerBusy) return;
  const slot = draftSlotKey.value;
  draftsByTarget[slot] = '';
  emit('steer', target, val, (ok: boolean) => {
    if (!ok && !draftsByTarget[slot]) {
      draftsByTarget[slot] = val;
    }
  });
}

function openReject() {
  if (!canReject.value || props.busy) return;
  rejecting.value = true;
  noteMissing.value = false;
  void nextTick(() => noteEl.value?.focus());
}

function cancelReject() {
  rejecting.value = false;
  rejectNote.value = '';
  noteMissing.value = false;
}

function submitReject() {
  if (!props.mission.inboxRow || props.busy) return;
  const reason = rejectNote.value.trim();
  if (!reason && props.mission.inboxRow.reject_requires_note) {
    noteMissing.value = true;
    return;
  }
  emit('decide', 'reject', reason);
  cancelReject();
}

defineExpose({ openReject });
</script>

<style scoped>
.tm-stage {
  container-type: inline-size;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  background: var(--nt-data-bg);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-m);
  overflow: hidden;
}

.tm-stage__head {
  flex: none;
  padding: var(--nt-space-2) var(--nt-space-3);
  background: var(--nt-data-raised);
  border-bottom: 1px solid var(--nt-border-0);
  border-left: 3px solid var(--nt-border-2);
}

.tm-stage__head--running {
  border-left-color: var(--nt-run);
}

.tm-stage__head--watch {
  border-left-color: var(--nt-warn);
}

.tm-stage__head--alert {
  border-left-color: var(--nt-danger);
}

.tm-stage__head--ok {
  border-left-color: var(--nt-success);
}

.tm-stage__identity {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.tm-avatar {
  flex: none;
}

.tm-avatar-img {
  flex: none;
  width: 28px;
  height: 28px;
  border-radius: var(--nt-radius-pill);
  object-fit: cover;
}

.tm-avatar-img--sm {
  width: 24px;
  height: 24px;
}

.tm-stage__titles {
  flex: 1;
  min-width: 0;
}

.tm-stage__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.tm-stage__title {
  margin: 0;
  overflow: hidden;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  line-height: 1.35;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-stage__head-right {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.tm-stage__time {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-stage__time--late {
  color: var(--nt-danger);
  font-weight: 600;
}

.tm-back-btn {
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-accent);
  font-size: var(--nt-fs-micro);
  line-height: 1.7;
  white-space: nowrap;
}

.tm-back-btn:hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
}

.tm-status-tag {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  line-height: 1.5;
}

.tm-status-tag--running {
  color: var(--nt-run);
  background: color-mix(in srgb, var(--nt-run) 12%, transparent);
}

.tm-status-tag--watch {
  color: var(--nt-warn);
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
}

.tm-status-tag--alert {
  color: var(--nt-danger);
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent);
}

.tm-status-tag--ok {
  color: var(--nt-success);
  background: color-mix(in srgb, var(--nt-success) 10%, transparent);
}

.tm-status-tag--idle {
  color: var(--nt-text-3);
  background: var(--nt-tile-bg);
}

.tm-wave {
  display: inline-flex;
  align-items: flex-end;
  gap: calc(var(--nt-space-1) / 2);
  height: 10px;
}

.tm-wave i {
  display: block;
  width: 2px;
  border-radius: 1px;
  background: currentcolor;
  animation: tm-wave-bar 0.9s ease-in-out infinite;
}

.tm-wave i:nth-child(1) {
  height: 4px;
}

.tm-wave i:nth-child(2) {
  height: 9px;
  animation-delay: 0.2s;
}

.tm-wave i:nth-child(3) {
  height: 6px;
  animation-delay: 0.4s;
}

@keyframes tm-wave-bar {
  0%,
  100% {
    transform: scaleY(0.45);
  }

  50% {
    transform: scaleY(1.08);
  }
}

/* 中部滚动区 */
.tm-stage__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: var(--nt-space-3);
  min-height: 0;
  padding: var(--nt-space-3);
  overflow-y: auto;
  overscroll-behavior: contain;
  contain: layout style;
}

.tm-trace-loading {
  margin: 0;
  color: var(--nt-run);
  font-size: var(--nt-fs-caption);
}

/* ══ 三合一诊断与操作指引卡（执行链路 / 当前问题 / 处理方式） ══ */
.tm-diag {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3);
  border: 1px solid var(--nt-border-0);
  border-left: 3px solid var(--nt-border-2);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-raised);
}

.tm-diag--running {
  border-left-color: var(--nt-run);
}

.tm-diag--watch {
  border-left-color: var(--nt-warn);
}

.tm-diag--alert {
  border-left-color: var(--nt-danger);
}

.tm-diag--ok {
  border-left-color: var(--nt-success);
}

.tm-diag__row {
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr);
  align-items: baseline;
  gap: var(--nt-space-2);
}

.tm-diag__row--fix {
  padding-top: var(--nt-space-2);
  border-top: 1px dashed var(--nt-border-0);
}

.tm-diag__k {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  white-space: nowrap;
}

.tm-diag__k--accent {
  color: var(--nt-accent);
}

.tm-diag__v {
  min-width: 0;
}

.tm-diag__chain {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.tm-chain-pill {
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
  line-height: 1.65;
}

.tm-chain-arrow {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-diag__headline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.tm-err-code {
  padding: 0 var(--nt-space-2);
  border: 1px solid color-mix(in srgb, var(--nt-danger) 48%, transparent);
  border-radius: var(--nt-radius-s);
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent);
  color: var(--nt-danger);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  line-height: 1.6;
}

.tm-diag__summary {
  max-width: 72ch;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-body);
  font-weight: 600;
  line-height: 1.5;
}

.tm-diag__reasons {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  margin: var(--nt-space-1) 0 0;
  padding-left: var(--nt-space-4);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  line-height: 1.45;
}

.tm-diag__note {
  margin: var(--nt-space-1) 0 0;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-diag__guide {
  margin: 0;
  max-width: 72ch;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  line-height: 1.5;
}

.tm-quick-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
  margin-top: var(--nt-space-2);
}

.tm-quick-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-data-inset);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
  text-decoration: none;
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.tm-quick-chip:disabled {
  opacity: 45%;
  cursor: not-allowed;
}

.tm-quick-chip:hover:not(:disabled) {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.tm-quick-chip--accent {
  border-color: var(--nt-accent-border);
  color: var(--nt-accent);
}

/* ══ 参战 Agent 执行情况矩阵 ══ */
.tm-wf-section {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.tm-sec-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.tm-sec-head__title {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.tm-sec-head__sub {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-wf-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
  gap: var(--nt-space-2);
}

.tm-wf-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border: 1px solid var(--nt-border-0);
  border-left: 3px solid var(--nt-border-2);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-raised);
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition);
}

.tm-wf-card--running {
  border-left-color: var(--nt-run);
}

.tm-wf-card--watch {
  border-left-color: var(--nt-warn);
}

.tm-wf-card--alert {
  border-left-color: var(--nt-danger);
}

.tm-wf-card--ok {
  border-left-color: var(--nt-success);
}

.tm-wf-card:hover {
  border-color: var(--nt-accent-border);
  border-left-width: 3px;
}

.tm-wf-card__main {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  cursor: pointer;
}

.tm-wf-card__top {
  display: flex;
  align-items: center;
  gap: var(--nt-space-1);
}

.tm-wf-card__name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-role-pill {
  flex: none;
  padding: 0 var(--nt-space-1);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  line-height: 1.4;
}

.tm-wf-card__state {
  flex: none;
  font-size: var(--nt-fs-micro);
}

.tm-wf-card__desc {
  margin: 0;
  overflow: hidden;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.45;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-wf-card__bar {
  display: block;
  width: 100%;
  height: 3px;
}

.tm-wf-card__foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-1);
  border-top: 1px solid var(--nt-border-0);
}

.tm-wf-card__actions {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-3);
}

.tm-link-btn {
  padding: 0;
  border: 0;
  background: transparent;
  cursor: pointer;
}

.tm-card-link {
  display: inline-flex;
  align-items: center;
  gap: calc(var(--nt-space-1) / 2);
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  cursor: pointer;
}

.tm-card-link:hover {
  color: var(--nt-accent);
}

.tm-card-link--chat {
  color: var(--nt-accent);
}

.tm-bar-bg {
  fill: var(--nt-data-inset);
}

.tm-bar-fill--running {
  fill: var(--nt-run);
}

.tm-bar-fill--watch {
  fill: var(--nt-warn);
}

.tm-bar-fill--alert {
  fill: var(--nt-danger);
}

.tm-bar-fill--ok {
  fill: var(--nt-success);
}

.tm-bar-fill--idle {
  fill: var(--nt-border-2);
}

/* AI 推理摘要与工具流 */
.tm-cot {
  padding: var(--nt-space-3);
  border: 1px solid color-mix(in srgb, var(--nt-ai) 24%, transparent);
  border-left: 3px solid var(--nt-ai);
  border-radius: var(--nt-radius-s);
  background: color-mix(in srgb, var(--nt-ai) 5%, var(--nt-data-inset));
}

.tm-cot__body {
  margin: 0;
  max-width: 72ch;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-body);
  line-height: 1.55;
}

.tm-steps {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.tm-step {
  border: 1px solid var(--nt-border-0);
  border-left: 3px solid var(--nt-border-2);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-raised);
  overflow: hidden;
}

.tm-step--running {
  border-left-color: var(--nt-run);
}

.tm-step--watch {
  border-left-color: var(--nt-warn);
}

.tm-step--alert {
  border-left-color: var(--nt-danger);
}

.tm-step--ok {
  border-left-color: var(--nt-success);
}

.tm-step__head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  width: 100%;
  padding: var(--nt-space-2) var(--nt-space-3);
  border: 0;
  background: transparent;
  text-align: left;
}

.tm-step__head:hover {
  background: var(--nt-tile-hover);
}

.tm-step__name {
  overflow: hidden;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-step__kind {
  flex: none;
  padding: 0 var(--nt-space-1);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  color: var(--nt-text-3);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
}

.tm-step__spacer {
  flex: 1;
}

.tm-step__wf {
  flex: none;
  width: 64px;
  height: 5px;
}

.tm-step__dur {
  flex: none;
  font-size: var(--nt-fs-micro);
}

.tm-text--running {
  color: var(--nt-run);
}

.tm-text--watch {
  color: var(--nt-warn);
}

.tm-text--alert {
  color: var(--nt-danger);
}

.tm-text--ok {
  color: var(--nt-success);
}

.tm-text--idle {
  color: var(--nt-text-3);
}

.tm-step__preview {
  padding: var(--nt-space-2) var(--nt-space-3);
  border-top: 1px solid var(--nt-border-0);
  background: var(--nt-data-inset);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* 终端与 JSON 块 */
.tm-terminal {
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  overflow: hidden;
}

.tm-terminal__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-1) var(--nt-space-3);
  background: var(--nt-data-raised);
  border-bottom: 1px solid var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
}

.tm-copy-btn {
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.6;
}

.tm-copy-btn:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
}

.tm-terminal__pre {
  margin: 0;
  max-height: 180px;
  padding: var(--nt-space-3);
  overflow: auto;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.tm-cursor {
  display: inline-block;
  width: 7px;
  height: 13px;
  margin-left: var(--nt-space-1);
  vertical-align: text-bottom;
  background: var(--nt-run);
  animation: tm-blink 0.9s steps(2) infinite;
}

@keyframes tm-blink {
  50% {
    opacity: 0%;
  }
}

/* ══ 实时中间对话气泡区 ══ */
.tm-chat-thread {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-0);
}

.tm-chat-list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.tm-bubble {
  max-width: 88%;
  padding: var(--nt-space-2) var(--nt-space-3);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-raised);
}

.tm-bubble--user {
  align-self: flex-end;
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
}

.tm-bubble--assistant {
  align-self: flex-start;
  border-left: 3px solid var(--nt-ai);
}

.tm-bubble__meta {
  margin-bottom: calc(var(--nt-space-1) / 2);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-bubble__text {
  margin: 0;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.tm-bubble__md {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  line-height: 1.58;
  overflow-wrap: anywhere;
}

.tm-bubble__md :deep(p) {
  margin: 0 0 6px;
}

.tm-bubble__md :deep(p:last-child) {
  margin-bottom: 0;
}

.tm-bubble__md :deep(ul),
.tm-bubble__md :deep(ol) {
  margin: 4px 0 8px;
  padding-left: 18px;
}

.tm-bubble__md :deep(code) {
  padding: 1px 4px;
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-accent);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
}

.tm-diag__summary--clamp {
  display: -webkit-box;
  overflow: hidden;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
}

.tm-chat-proc {
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  overflow: hidden;
}

.tm-chat-proc--live {
  border-color: var(--nt-accent-border);
}

.tm-chat-proc__bar {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  width: 100%;
  padding: 6px var(--nt-space-3);
  border: 0;
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  text-align: left;
  cursor: pointer;
}

.tm-chat-proc__bar:hover {
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.tm-chat-proc__spin {
  flex: none;
  width: 11px;
  height: 11px;
  border: 2px solid var(--nt-accent-soft);
  border-top-color: var(--nt-run);
  border-radius: var(--nt-radius-pill);
  animation: tm-proc-spin 0.85s linear infinite;
}

@keyframes tm-proc-spin {
  to {
    transform: rotate(360deg);
  }
}

.tm-chat-proc__ico {
  flex: none;
  color: var(--nt-success);
}

.tm-chat-proc__title {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-chat-proc__badge {
  flex: none;
  padding: 0 6px;
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-data-raised);
  color: var(--nt-text-2);
}

.tm-chat-proc__chev {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 2px;
}

.tm-chat-proc__list {
  max-height: 200px;
  margin: 0;
  padding: 4px var(--nt-space-3) 8px;
  overflow-y: auto;
  list-style: none;
  border-top: 1px solid var(--nt-border-0);
}

.tm-chat-proc__item {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: 4px 0;
  font-size: var(--nt-fs-micro);
  cursor: pointer;
}

.tm-chat-proc__item + .tm-chat-proc__item {
  border-top: 1px dashed var(--nt-border-0);
}

.tm-chat-proc__kind {
  flex: none;
  padding: 0 4px;
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  color: var(--nt-text-3);
}

.tm-chat-proc__name {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  color: var(--nt-text-1);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-chat-proc__dur {
  flex: none;
}

.tm-stop-btn {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid color-mix(in srgb, var(--nt-danger) 55%, var(--nt-border-1));
  border-radius: var(--nt-radius-s);
  background: color-mix(in srgb, var(--nt-danger) 14%, var(--nt-data-raised));
  color: var(--nt-danger);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.tm-stop-btn:hover:not(:disabled) {
  border-color: var(--nt-danger);
}

.tm-inline-drawer {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  background: var(--nt-data-inset);
  border-top: 1px solid var(--nt-border-0);
}

.tm-inline-drawer--col {
  flex-direction: column;
  align-items: stretch;
}

.tm-reject-btns {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

/* ══ 常驻内嵌对话输入栏（支持一键切 Agent 对话） ══ */
.tm-chat-bar {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  background: var(--nt-data-inset);
  border-top: 1px solid var(--nt-border-0);
}

.tm-chat-target {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  max-width: 128px;
  height: 28px;
  padding: 0 var(--nt-space-2) 0 var(--nt-space-1);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-data-raised);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
}

.tm-chat-target:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
}

.tm-chat-target__img {
  width: 18px;
  height: 18px;
  border-radius: var(--nt-radius-pill);
  object-fit: cover;
}

.tm-chat-target__name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-target-menu {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 188px;
  padding: var(--nt-space-1);
  background: var(--nt-data-raised);
}

.tm-target-menu__item {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-1) var(--nt-space-2);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  text-align: left;
}

.tm-target-menu__item:hover {
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.tm-target-menu__item--active {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.tm-target-menu__st {
  margin-left: auto;
  font-size: var(--nt-fs-micro);
}

.tm-chat-bar__input {
  flex: 1;
  min-width: 0;
  height: 28px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-field-border);
  border-radius: var(--nt-radius-s);
  background: var(--nt-field-bg);
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  outline: none;
}

.tm-chat-bar__input:focus {
  border-color: var(--nt-accent-border);
}

.tm-chat-bar__input::placeholder {
  color: var(--nt-text-3);
}

.tm-send-btn {
  flex: none;
  display: inline-grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid var(--nt-accent);
  border-radius: var(--nt-radius-s);
  background: var(--nt-accent);
  color: var(--nt-on-accent);
}

.tm-send-btn:disabled {
  border-color: var(--nt-border-1);
  background: var(--nt-data-raised);
  color: var(--nt-text-3);
  opacity: 55%;
  cursor: not-allowed;
}

/* ══ 仿 Antigravity 底部一体栏 ══ */
.tm-stage__foot {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  background: var(--nt-data-raised);
  border-top: 1px solid var(--nt-border-0);
}

.tm-telemetry {
  display: flex;
  flex: 1;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-1);
  min-width: 0;
  overflow: hidden;
}

.tm-gauge-chip {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 26px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-data-inset);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.tm-gauge-chip:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
  background: var(--nt-accent-soft);
}

.tm-gauge-chip__ring {
  width: 15px;
  height: 15px;
  transform: rotate(-90deg);
}

.tm-ring-track {
  fill: none;
  stroke: var(--nt-border-1);
  stroke-width: 2.2;
}

.tm-ring-arc {
  fill: none;
  stroke: var(--nt-accent);
  stroke-width: 2.2;
  stroke-linecap: round;
}

.tm-gauge-chip__icon--ai {
  color: var(--nt-ai);
}

.tm-gauge-chip__icon--run {
  color: var(--nt-run);
}

.tm-gauge-chip__model {
  max-width: 84px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tm-pop {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  min-width: 196px;
  padding: var(--nt-space-3);
  background: var(--nt-data-raised);
  color: var(--nt-text-1);
}

.tm-pop__title {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
}

.tm-pop__hero {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-title);
  font-weight: 600;
}

.tm-pop__bar {
  display: block;
  width: 100%;
  height: 6px;
}

.tm-pop__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.tm-pop__row strong {
  color: var(--nt-text-0);
}

.tm-pop__sub {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tm-icon-actions {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--nt-space-1);
}

.tm-icon-btn {
  display: inline-grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-text-1);
  text-decoration: none;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.tm-icon-btn:disabled {
  opacity: 45%;
  cursor: not-allowed;
}

.tm-icon-btn:hover:not(:disabled) {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.tm-icon-btn--primary {
  border-color: var(--nt-accent);
  background: var(--nt-accent);
  color: var(--nt-on-accent);
}

.tm-icon-btn--primary:hover:not(:disabled) {
  border-color: var(--nt-accent);
  background: color-mix(in srgb, var(--nt-accent) 88%, var(--nt-text-0));
  color: var(--nt-on-accent);
}

.tm-icon-btn--danger {
  border-color: color-mix(in srgb, var(--nt-danger) 48%, transparent);
  color: var(--nt-danger);
}

.tm-icon-btn--danger:hover:not(:disabled) {
  border-color: var(--nt-danger);
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent);
  color: var(--nt-danger);
}

@media (pointer: coarse) {
  .tm-icon-btn {
    width: 40px;
    height: 40px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .tm-wave i,
  .tm-cursor {
    animation: none;
  }
}
</style>
