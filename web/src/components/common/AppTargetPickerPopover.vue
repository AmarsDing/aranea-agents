<template>
  <!--
    全平台统一公共「对话对象 / 工具 / 团队协作 / 标准流程 / 部门人员」级联选择面板（AppTargetPickerPopover）：
      1. 顶部搜索框 + 单行分类胶囊导航（全部 | 工具 | 团队 | 流程 | 部门/人员）
      2. 第一层：精灵 · 自动安排（默认全局统筹）
      3. 第二层：工具（直连本地代码库，全部视图精选前 4 项防霸屏，支持一键展开全部或切标签页查看）
      4. 第三层：交给团队去做（Team）：多 Agent 协同编排团队（展示协作拓扑模式、成员规模与活跃态）
      5. 第四层：按照流程去做（Flow）：确定性标准工作流（展示审批门徽标、节点步数与适用场景提示）
      6. 第五层：部门/人员树：按公司分组 + 总经理直达 + 悬停部门右侧级联展开「部门主管 + 具体到每个人」+ 独立管家
  -->
  <div class="tap-root" data-test="app-target-picker" @mouseleave="scheduleCloseFlyout">
    <label class="tap-search" @click.stop>
      <q-icon name="search" size="15px" class="tap-search__icon" aria-hidden="true" />
      <input
        ref="searchInputEl"
        v-model="query"
        type="search"
        autocomplete="off"
        spellcheck="false"
        class="tap-search__input"
        :placeholder="t('taskBoard.createDialog.searchRecipient')"
        :aria-label="t('taskBoard.createDialog.searchRecipient')"
        @keydown.down.prevent="moveFlat(1)"
        @keydown.up.prevent="moveFlat(-1)"
        @keydown.enter.prevent="pickFlatActive"
      />
    </label>

    <!-- 单行紧凑分类筛选条（仅当存在至少两类对象且未处于搜索态时展示） -->
    <div
      v-if="!trimmedQuery && categoryTabs.length > 2"
      class="tap-tabs"
      role="tablist"
      :aria-label="t('taskBoard.actions.dispatch')"
      @mouseenter="closeFlyoutNow"
    >
      <button
        v-for="tab in categoryTabs"
        :key="tab.key"
        type="button"
        role="tab"
        class="tap-tab"
        :class="{ 'tap-tab--on': activeTab === tab.key }"
        :data-test="`tap-tab-${tab.key}`"
        :aria-selected="activeTab === tab.key"
        @click="switchTab(tab.key)"
      >
        <span>{{ tab.label }}</span>
        <span v-if="tab.count > 0" class="tap-tab__cnt today-mono">{{ tab.count }}</span>
      </button>
    </div>

    <p v-if="isLoading && !hasAnyItems" class="tap-note">{{ t('taskBoard.dispatch.loading') }}</p>
    <p v-else-if="hasError && !hasAnyItems" class="tap-note tap-note--danger" role="alert">
      {{ t('taskBoard.dispatch.loadFailed') }}
    </p>

    <!-- ══ 搜索态：跨精灵、团队、流程、编码工具、公司、部门、主管与个人扁平直达 ══ -->
    <div v-else-if="trimmedQuery" class="tap-scroll" role="listbox" :aria-label="t('taskBoard.actions.dispatch')">
      <p v-if="searchResults.length === 0" class="tap-note">{{ t('taskBoard.dispatch.empty') }}</p>
      <div v-else class="tap-list">
        <button
          v-for="(hit, idx) in searchResults"
          :key="`${hit.recipient.kind}:${hit.recipient.id}`"
          type="button"
          role="option"
          class="tap-card tap-card--tool"
          :class="{
            'tap-card--on': isSelected(hit.recipient) || idx === flatActiveIdx,
            'tap-card--disabled': hit.disabled,
          }"
          :aria-selected="isSelected(hit.recipient)"
          :disabled="hit.disabled"
          @mousemove="flatActiveIdx = idx"
          @click="selectRecipient(hit.recipient)"
        >
          <img
            v-if="hit.logoSrc && !brokenLogos[hit.recipient.key]"
            :src="hit.logoSrc"
            alt=""
            class="tap-avatar tap-avatar--img"
            @error="markLogoBroken(hit.recipient.key)"
          />
          <span
            v-else-if="hit.recipient.kind === 'flow'"
            class="tap-avatar tap-avatar--flow"
            aria-hidden="true"
          >
            <q-icon name="account_tree" size="14px" />
          </span>
          <span
            v-else-if="hit.recipient.kind === 'team'"
            class="tap-avatar tap-avatar--team"
            aria-hidden="true"
          >
            <q-icon name="groups" size="14px" />
          </span>
          <AgentAvatarQ
            v-else-if="hit.recipient.kind === 'agent' && hit.recipient.icon"
            :icon="hit.recipient.icon"
            :alt="hit.recipient.name"
            size="24px"
            rounded
            avatar-class="tap-avatar"
          />
          <span v-else-if="isSpiritRecipient(hit.recipient)" class="tap-avatar tap-avatar--spirit" aria-hidden="true">
            <q-icon name="auto_awesome" size="14px" />
          </span>
          <AgentAvatarQ
            v-else-if="hit.recipient.kind === 'agent'"
            icon=""
            :alt="hit.recipient.name"
            size="24px"
            rounded
            avatar-class="tap-avatar"
          />
          <span v-else class="tap-avatar tap-avatar--letter" aria-hidden="true">
            <q-icon name="terminal" size="14px" />
          </span>

          <span class="tap-card__body">
            <span class="tap-card__title-row">
              <span class="tap-card__name">{{ hit.recipient.name }}</span>
              <span
                v-if="hit.badge"
                class="tap-tag"
                :class="{
                  'tap-tag--rec': hit.badgeTone === 'rec',
                  'tap-tag--team': hit.badgeTone === 'team',
                  'tap-tag--flow': hit.badgeTone === 'flow',
                }"
              >
                {{ hit.badge }}
              </span>
            </span>
          </span>

          <span class="tap-sub-meta">{{ hit.meta }}</span>
          <q-icon v-if="isSelected(hit.recipient)" name="check" size="14px" class="tap-check" aria-hidden="true" />
        </button>
      </div>
    </div>

    <!-- ══ 常态：五维业务编排分层卡片 + 部门悬停级联选主管/具体人员 ══ -->
    <div
      v-else
      ref="scrollEl"
      class="tap-scroll"
      role="listbox"
      :aria-label="t('taskBoard.actions.dispatch')"
      @scroll.passive="closeFlyoutNow"
    >
      <p v-if="!hasAnyItems" class="tap-note">{{ t('taskBoard.dispatch.empty') }}</p>

      <!-- 1. 顶部精灵默认主卡（全部 & 人员·部门） -->
      <button
        v-if="spiritItem && (activeTab === 'all' || activeTab === 'org')"
        type="button"
        role="option"
        class="tap-card tap-card--spirit"
        :class="{ 'tap-card--on': isSelected(spiritItem.recipient) }"
        data-test="tap-spirit"
        :aria-selected="isSelected(spiritItem.recipient)"
        @mouseenter="closeFlyoutNow"
        @click="selectRecipient(spiritItem.recipient)"
      >
        <AgentAvatarQ
          v-if="spiritItem.recipient.icon"
          :icon="spiritItem.recipient.icon"
          :alt="spiritItem.recipient.name"
          size="24px"
          rounded
          avatar-class="tap-avatar"
        />
        <span v-else class="tap-avatar tap-avatar--spirit" aria-hidden="true">
          <q-icon name="auto_awesome" size="14px" />
        </span>

        <span class="tap-card__body">
          <span class="tap-card__title-row">
            <span class="tap-card__name">{{ t('chat.to.spirit') }}</span>
            <span class="tap-tag">{{ t('chat.to.default') }}</span>
          </span>
        </span>

        <span class="tap-status tap-status--ok">
          <i class="tap-dot tap-dot--ok" aria-hidden="true" />
          <span>{{ t('chat.to.status.ready') }}</span>
        </span>
        <q-icon
          v-if="isSelected(spiritItem.recipient)"
          name="check"
          size="14px"
          class="tap-check"
          aria-hidden="true"
        />
        <q-tooltip v-if="spiritItem.overview" :delay="280" max-width="300px">
          {{ spiritItem.overview }}
        </q-tooltip>
      </button>

      <!-- 2. 工具 · 直连代码库，不经精灵 -->
      <section
        v-if="showTools && toolItems.length > 0 && (activeTab === 'all' || activeTab === 'tool')"
        class="tap-sec"
        @mouseenter="closeFlyoutNow"
      >
        <header class="tap-sec__head">
          <span class="tap-sec__title">{{ t('taskBoard.createDialog.pickerToolsTitle') }}</span>
          <span class="tap-sec__count today-mono">{{ toolItems.length }}</span>
        </header>
        <div class="tap-list">
          <button
            v-for="tool in displayedTools"
            :key="`tool:${tool.recipient.key}`"
            type="button"
            role="option"
            class="tap-card tap-card--tool"
            :class="{
              'tap-card--on': isSelected(tool.recipient),
              'tap-card--disabled': tool.busy,
            }"
            data-test="tap-tool"
            :aria-selected="isSelected(tool.recipient)"
            :disabled="tool.busy"
            @click="selectTool(tool)"
          >
            <img
              v-if="tool.logoSrc && !brokenLogos[tool.recipient.key]"
              :src="tool.logoSrc"
              alt=""
              class="tap-avatar tap-avatar--img"
              @error="markLogoBroken(tool.recipient.key)"
            />
            <span v-else class="tap-avatar tap-avatar--letter" aria-hidden="true">
              {{ initialOf(tool.recipient.name) }}
            </span>

            <span class="tap-card__body">
              <span class="tap-card__title-row">
                <span class="tap-card__name">{{ tool.recipient.name }}</span>
                <span v-if="tool.recommended" class="tap-tag tap-tag--rec">{{ t('chat.to.recommended') }}</span>
              </span>
            </span>

            <span class="tap-status" :class="`tap-status--${tool.statusTone}`">
              <i class="tap-dot" :class="`tap-dot--${tool.statusTone}`" aria-hidden="true" />
              <span>{{ t(`chat.to.status.${tool.statusKey}`) }}</span>
            </span>
            <q-icon
              v-if="isSelected(tool.recipient)"
              name="check"
              size="14px"
              class="tap-check"
              aria-hidden="true"
            />
            <q-tooltip :delay="260" max-width="280px">
              {{ toolHoverText(tool) }}
            </q-tooltip>
          </button>

          <button
            v-if="activeTab === 'all' && toolItems.length > COLLAPSED_TOOL_COUNT"
            type="button"
            class="tap-more-btn"
            data-test="tap-expand-tools"
            @click="expandedTools = !expandedTools"
          >
            <span>{{
              expandedTools
                ? t('taskBoard.createDialog.pickerCollapseTools')
                : t('taskBoard.createDialog.pickerShowAllTools', { n: toolItems.length })
            }}</span>
            <q-icon :name="expandedTools ? 'expand_less' : 'expand_more'" size="15px" aria-hidden="true" />
          </button>
        </div>
      </section>

      <!-- 3. 交给团队去做（Team 多 Agent 协同编排） -->
      <section
        v-if="teamItems.length > 0 && (activeTab === 'all' || activeTab === 'team')"
        class="tap-sec"
        @mouseenter="closeFlyoutNow"
      >
        <header class="tap-sec__head">
          <span class="tap-sec__title">{{ t('taskBoard.createDialog.pickerTeamsTitle') }}</span>
          <span class="tap-sec__count today-mono">{{ teamItems.length }}</span>
        </header>
        <div class="tap-list">
          <button
            v-for="tm in displayedTeams"
            :key="`team:${tm.recipient.id}`"
            type="button"
            role="option"
            class="tap-card tap-card--team"
            :class="{ 'tap-card--on': isSelected(tm.recipient) }"
            data-test="tap-team"
            :aria-selected="isSelected(tm.recipient)"
            @click="selectRecipient(tm.recipient)"
          >
            <span class="tap-avatar tap-avatar--team" aria-hidden="true">
              <q-icon name="groups" size="15px" />
            </span>

            <span class="tap-card__body">
              <span class="tap-card__title-row">
                <span class="tap-card__name">{{ tm.recipient.name }}</span>
                <span class="tap-tag tap-tag--team">{{ teamModeLabel(tm.modeKey) }}</span>
              </span>
            </span>

            <span v-if="tm.hasActiveRun" class="tap-status tap-status--ok">
              <i class="tap-dot tap-dot--ok" aria-hidden="true" />
            </span>
            <span v-if="tm.memberCount > 0" class="tap-sub-meta today-mono">
              {{ t('taskBoard.createDialog.pickerPeopleCount', { n: tm.memberCount }) }}
            </span>
            <q-icon v-if="isSelected(tm.recipient)" name="check" size="14px" class="tap-check" aria-hidden="true" />
            <q-tooltip v-if="tm.overview" :delay="240" max-width="300px">
              {{ tm.overview }}
            </q-tooltip>
          </button>

          <button
            v-if="activeTab === 'all' && teamItems.length > COLLAPSED_TEAM_COUNT"
            type="button"
            class="tap-more-btn"
            data-test="tap-expand-teams"
            @click="expandedTeams = !expandedTeams"
          >
            <span>{{
              expandedTeams
                ? t('taskBoard.createDialog.pickerCollapseTeams')
                : t('taskBoard.createDialog.pickerShowAllTeams', { n: teamItems.length })
            }}</span>
            <q-icon :name="expandedTeams ? 'expand_less' : 'expand_more'" size="15px" aria-hidden="true" />
          </button>
        </div>
      </section>

      <!-- 4. 按照流程去做（Flow 标准工作流 / 状态图编排） -->
      <section
        v-if="showFlows && flowItems.length > 0 && (activeTab === 'all' || activeTab === 'flow')"
        class="tap-sec"
        @mouseenter="closeFlyoutNow"
      >
        <header class="tap-sec__head">
          <span class="tap-sec__title">{{ t('taskBoard.createDialog.pickerFlowsTitle') }}</span>
          <span class="tap-sec__count today-mono">{{ flowItems.length }}</span>
        </header>
        <div class="tap-list">
          <button
            v-for="fl in flowItems"
            :key="`flow:${fl.recipient.id}`"
            type="button"
            role="option"
            class="tap-card tap-card--flow"
            :class="{ 'tap-card--on': isSelected(fl.recipient) }"
            data-test="tap-flow"
            :aria-selected="isSelected(fl.recipient)"
            @click="selectRecipient(fl.recipient)"
          >
            <span class="tap-avatar tap-avatar--flow" aria-hidden="true">
              <q-icon name="account_tree" size="14px" />
            </span>

            <span class="tap-card__body">
              <span class="tap-card__title-row">
                <span class="tap-card__name">{{ fl.recipient.name }}</span>
                <span v-if="fl.hasApproval" class="tap-tag tap-tag--flow">
                  {{ t('taskBoard.createDialog.pickerFlowApproval') }}
                </span>
              </span>
            </span>

            <span v-if="fl.stepCount > 0" class="tap-sub-meta today-mono">
              {{ t('taskBoard.createDialog.pickerFlowSteps', { n: fl.stepCount }) }}
            </span>
            <q-icon v-if="isSelected(fl.recipient)" name="check" size="14px" class="tap-check" aria-hidden="true" />
            <q-tooltip v-if="fl.description" :delay="240" max-width="300px">
              {{ fl.description }}
            </q-tooltip>
          </button>
        </div>
      </section>

      <!-- 5. 部门/人员组织树（悬停部门在侧边展开「部门主管 + 具体成员」） -->
      <section v-if="companyItems.length > 0 && (activeTab === 'all' || activeTab === 'org')" class="tap-sec">
        <header class="tap-sec__head">
          <span class="tap-sec__title">{{ t('taskBoard.createDialog.pickerOrgTitle') }}</span>
        </header>

        <div class="tap-companies">
          <div v-for="co in companyItems" :key="co.id" class="tap-co">
            <div class="tap-co__head" @mouseenter="closeFlyoutNow">
              <span class="tap-co__title">
                <i class="tap-co__dot" :class="`tap-co__dot--${co.domain}`" aria-hidden="true" />
                <span class="tap-co__name">{{ co.name }}</span>
              </span>

              <button
                v-if="co.ceo"
                type="button"
                class="tap-ceo-chip"
                :class="{ 'tap-ceo-chip--on': isSelected(co.ceo.recipient) }"
                data-test="tap-ceo"
                @click="selectRecipient(co.ceo.recipient)"
              >
                <AgentAvatarQ :icon="co.ceo.recipient.icon || ''" :alt="co.ceo.recipient.name" size="16px" rounded />
                <span>{{ t('taskBoard.createDialog.pickerPickCeo') }}</span>
                <q-icon v-if="isSelected(co.ceo.recipient)" name="check" size="12px" aria-hidden="true" />
              </button>
            </div>

            <div v-if="co.depts.length > 0" class="tap-depts">
              <button
                v-for="dept in co.depts"
                :key="dept.id"
                type="button"
                class="tap-dept-row"
                :class="{
                  'tap-dept-row--hover': activeDept?.id === dept.id,
                  'tap-dept-row--on': isDeptSelected(dept),
                }"
                data-test="tap-dept"
                :aria-expanded="activeDept?.id === dept.id"
                @mouseenter="openDeptFlyout(dept, $event)"
                @focus="openDeptFlyout(dept, $event)"
                @click="onDeptRowClick(dept, $event)"
              >
                <span class="tap-dept-row__name">{{ dept.name }}</span>
                <span class="tap-dept-row__right">
                  <q-icon v-if="isDeptSelected(dept)" name="check" size="13px" class="tap-check" aria-hidden="true" />
                  <span class="tap-dept-row__cnt today-mono">
                    {{ t('taskBoard.createDialog.pickerPeopleCount', { n: dept.totalCount }) }}
                  </span>
                  <q-icon name="chevron_right" size="15px" class="tap-dept-row__arrow" aria-hidden="true" />
                </span>
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 6. 独立管家与专项助手 -->
      <section
        v-if="standaloneAgentItems.length > 0 && (activeTab === 'all' || activeTab === 'org')"
        class="tap-sec"
        @mouseenter="closeFlyoutNow"
      >
        <header class="tap-sec__head">
          <span class="tap-sec__title">{{ t('taskBoard.createDialog.pickerPeersTitle') }}</span>
        </header>
        <div class="tap-peer-grid">
          <button
            v-for="peer in standaloneAgentItems"
            :key="`${peer.recipient.kind}:${peer.recipient.id}`"
            type="button"
            role="option"
            class="tap-card tap-card--peer"
            :class="{ 'tap-card--on': isSelected(peer.recipient) }"
            data-test="tap-peer"
            :aria-selected="isSelected(peer.recipient)"
            @click="selectRecipient(peer.recipient)"
          >
            <AgentAvatarQ
              :icon="peer.recipient.icon || ''"
              :alt="peer.recipient.name"
              size="20px"
              rounded
              avatar-class="tap-avatar"
            />
            <span class="tap-card__name">{{ peer.recipient.name }}</span>
            <q-icon v-if="isSelected(peer.recipient)" name="check" size="13px" class="tap-check" aria-hidden="true" />
            <q-tooltip v-if="peer.overview" :delay="240" max-width="300px">
              {{ peer.overview }}
            </q-tooltip>
          </button>
        </div>
      </section>
    </div>

    <!-- ══ 部门悬停级联子菜单（带上 q-menu 类避免触发外层 Quasar QMenu 误判外部点击关闭） ══ -->
    <Teleport to="body">
      <div
        v-if="activeDept"
        class="tap-flyout q-menu"
        role="listbox"
        data-test="tap-dept-flyout"
        :aria-label="activeDept.name"
        :style="{ left: `${flyoutPos.x}px`, top: `${flyoutPos.y}px` }"
        @mouseenter="cancelCloseFlyout"
        @mouseleave="scheduleCloseFlyout"
        @mousedown.stop
      >
        <header class="tap-flyout__head">
          <strong class="tap-flyout__title">{{ activeDept.name }}</strong>
          <span class="tap-flyout__co">{{ activeDept.companyName }}</span>
        </header>

        <div class="tap-flyout__scroll">
          <!-- 部门主管 -->
          <button
            v-if="activeDept.lead"
            type="button"
            role="option"
            class="tap-card tap-card--lead"
            :class="{ 'tap-card--on': isSelected(activeDept.lead.recipient) }"
            data-test="tap-dept-lead"
            :aria-selected="isSelected(activeDept.lead.recipient)"
            @click="selectRecipient(activeDept.lead.recipient)"
          >
            <AgentAvatarQ
              :icon="activeDept.lead.recipient.icon || ''"
              :alt="activeDept.lead.recipient.name"
              size="24px"
              rounded
              avatar-class="tap-avatar"
            />
            <span class="tap-card__body">
              <span class="tap-card__title-row">
                <span class="tap-card__name">{{ activeDept.lead.recipient.name }}</span>
                <span class="tap-tag tap-tag--rec">{{ t('taskBoard.createDialog.pickerDeptLeadTag') }}</span>
              </span>
            </span>
            <q-icon
              v-if="isSelected(activeDept.lead.recipient)"
              name="check"
              size="14px"
              class="tap-check"
              aria-hidden="true"
            />
          </button>

          <!-- 部门下具体成员 -->
          <template v-if="activeDept.members.length > 0">
            <div class="tap-flyout__sub">
              {{ t('taskBoard.createDialog.pickerDeptMembers') }} ({{ activeDept.members.length }})
            </div>
            <div class="tap-list">
              <button
                v-for="mem in activeDept.members"
                :key="mem.recipient.id"
                type="button"
                role="option"
                class="tap-card tap-card--member"
                :class="{ 'tap-card--on': isSelected(mem.recipient) }"
                data-test="tap-dept-member"
                :aria-selected="isSelected(mem.recipient)"
                @click="selectRecipient(mem.recipient)"
              >
                <AgentAvatarQ
                  :icon="mem.recipient.icon || ''"
                  :alt="mem.recipient.name"
                  size="24px"
                  rounded
                  avatar-class="tap-avatar"
                />
                <span class="tap-card__body">
                  <span class="tap-card__name">{{ mem.recipient.name }}</span>
                </span>
                <span v-if="mem.position && mem.position !== mem.recipient.name" class="tap-sub-meta">
                  {{ mem.position }}
                </span>
                <q-icon
                  v-if="isSelected(mem.recipient)"
                  name="check"
                  size="14px"
                  class="tap-check"
                  aria-hidden="true"
                />
              </button>
            </div>
          </template>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import { quotaText } from '../../features/conversations/dispatchTargets';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import {
  useDispatchCatalog,
  type CatalogCompanyItem,
  type CatalogDeptItem,
  type CatalogFlowItem,
  type CatalogPersonItem,
  type CatalogTeamItem,
  type CatalogToolItem,
  type TeamModeKey,
} from '../../features/tasks/useDispatchCatalog';
import { useTaskDispatch } from '../../features/tasks/useTaskDispatch';
import { recipientRef, type Recipient } from '../../features/today/command';

type PickerTabKey = 'all' | 'org' | 'team' | 'flow' | 'tool';

const COLLAPSED_TOOL_COUNT = 4;
const COLLAPSED_TEAM_COUNT = 5;

const props = withDefaults(
  defineProps<{
    selectedKey?: string;
    project?: string;
    autofocus?: boolean;
    showTools?: boolean;
    showFlows?: boolean;
  }>(),
  {
    selectedKey: '',
    project: '',
    autofocus: true,
    showTools: true,
    showFlows: true,
  },
);

const emit = defineEmits<{
  pick: [recipient: Recipient];
}>();

const { t } = useI18n();
const { catalog, loading: catLoading, error: catError, ensureCatalog } = useDispatchCatalog();
const { recipients: fallbackRecipients, recipientsStatus, ensureRecipients } = useTaskDispatch();

const searchInputEl = ref<HTMLInputElement | null>(null);
const scrollEl = ref<HTMLElement | null>(null);
const query = ref('');
const activeTab = ref<PickerTabKey>('all');
const expandedTools = ref(false);
const expandedTeams = ref(false);
const flatActiveIdx = ref(0);
const brokenLogos = ref<Record<string, boolean>>({});

const activeDept = ref<CatalogDeptItem | null>(null);
const flyoutPos = reactive({ x: 0, y: 0 });
let closeFlyoutTimer: ReturnType<typeof setTimeout> | null = null;

const trimmedQuery = computed(() => query.value.trim().toLowerCase());
const isLoading = computed(() => catLoading.value || recipientsStatus.value === 'loading');
const hasError = computed(() => Boolean(catError.value) && recipientsStatus.value === 'error');

const spiritItem = computed<CatalogPersonItem | null>(() => {
  if (catalog.value?.spirit) return catalog.value.spirit;
  const spiritLabel = t('chat.to.spirit').toLowerCase();
  const hit = fallbackRecipients.value.find(
    (r) => r.key === SPIRIT_AGENT_KEY || r.key === 'spirit' || (spiritLabel && r.name.toLowerCase().includes(spiritLabel)),
  );
  return hit ? { recipient: hit, position: '', overview: '', isLead: true } : null;
});

const toolItems = computed<CatalogToolItem[]>(() => (props.showTools ? (catalog.value?.tools ?? []) : []));
const companyItems = computed<CatalogCompanyItem[]>(() => catalog.value?.companies ?? []);
const flowItems = computed<CatalogFlowItem[]>(() => (props.showFlows ? (catalog.value?.flows ?? []) : []));

const teamItems = computed<CatalogTeamItem[]>(() => {
  const out: CatalogTeamItem[] = [];
  const seen = new Set<string>();
  for (const tm of catalog.value?.teams ?? []) {
    const k = recipientRef(tm.recipient);
    if (!seen.has(k)) {
      seen.add(k);
      out.push(tm);
    }
  }
  for (const fb of fallbackRecipients.value) {
    if (fb.kind !== 'team') continue;
    const k = recipientRef(fb);
    if (!seen.has(k)) {
      seen.add(k);
      out.push({
        recipient: fb,
        position: t('taskBoard.dispatch.team'),
        overview: '',
        isLead: false,
        modeKey: 'team',
        memberCount: 0,
        hasActiveRun: false,
      });
    }
  }
  return out;
});

const standaloneAgentItems = computed<CatalogPersonItem[]>(() => {
  const out: CatalogPersonItem[] = [];
  const seen = new Set<string>();
  if (spiritItem.value) seen.add(recipientRef(spiritItem.value.recipient));
  for (const co of companyItems.value) {
    if (co.ceo) seen.add(recipientRef(co.ceo.recipient));
    for (const d of co.depts) {
      if (d.lead) seen.add(recipientRef(d.lead.recipient));
      for (const m of d.members) seen.add(recipientRef(m.recipient));
    }
  }
  for (const ag of catalog.value?.standaloneAgents ?? []) {
    const k = recipientRef(ag.recipient);
    if (!seen.has(k)) {
      seen.add(k);
      out.push(ag);
    }
  }
  for (const fb of fallbackRecipients.value) {
    if (fb.kind !== 'agent') continue;
    const k = recipientRef(fb);
    if (!seen.has(k)) {
      seen.add(k);
      out.push({ recipient: fb, position: '', overview: '', isLead: false });
    }
  }
  return out;
});

const orgPeopleCount = computed(() => {
  let count = spiritItem.value ? 1 : 0;
  for (const co of companyItems.value) {
    if (co.ceo) count += 1;
    for (const d of co.depts) count += d.totalCount;
  }
  count += standaloneAgentItems.value.length;
  return count;
});

const categoryTabs = computed<Array<{ key: PickerTabKey; label: string; count: number }>>(() => {
  const tabs: Array<{ key: PickerTabKey; label: string; count: number }> = [
    { key: 'all', label: t('taskBoard.createDialog.pickerTabAll'), count: 0 },
  ];
  if (toolItems.value.length > 0) {
    tabs.push({ key: 'tool', label: t('taskBoard.createDialog.pickerTabTool'), count: toolItems.value.length });
  }
  if (teamItems.value.length > 0) {
    tabs.push({ key: 'team', label: t('taskBoard.createDialog.pickerTabTeam'), count: teamItems.value.length });
  }
  if (flowItems.value.length > 0) {
    tabs.push({ key: 'flow', label: t('taskBoard.createDialog.pickerTabFlow'), count: flowItems.value.length });
  }
  if (orgPeopleCount.value > 0) {
    tabs.push({ key: 'org', label: t('taskBoard.createDialog.pickerTabOrg'), count: orgPeopleCount.value });
  }
  return tabs;
});

const displayedTools = computed<CatalogToolItem[]>(() => {
  if (activeTab.value === 'tool' || expandedTools.value || toolItems.value.length <= COLLAPSED_TOOL_COUNT) {
    return toolItems.value;
  }
  const top = toolItems.value.slice(0, COLLAPSED_TOOL_COUNT);
  // 若当前已选中的编码工具在第 4 位之后，确保在折叠态也直接露出
  if (props.selectedKey.startsWith('tool:')) {
    const selectedTool = toolItems.value.find((tl) => isSelected(tl.recipient));
    if (selectedTool && !top.some((tl) => tl.recipient.key === selectedTool.recipient.key)) {
      return [...top.slice(0, COLLAPSED_TOOL_COUNT - 1), selectedTool];
    }
  }
  return top;
});

const displayedTeams = computed<CatalogTeamItem[]>(() => {
  if (activeTab.value === 'team' || expandedTeams.value || teamItems.value.length <= COLLAPSED_TEAM_COUNT) {
    return teamItems.value;
  }
  const top = teamItems.value.slice(0, COLLAPSED_TEAM_COUNT);
  if (props.selectedKey.startsWith('team:')) {
    const selectedTeam = teamItems.value.find((tm) => isSelected(tm.recipient));
    if (selectedTeam && !top.some((tm) => tm.recipient.id === selectedTeam.recipient.id)) {
      return [...top.slice(0, COLLAPSED_TEAM_COUNT - 1), selectedTeam];
    }
  }
  return top;
});

const hasAnyItems = computed(
  () =>
    Boolean(spiritItem.value) ||
    companyItems.value.length > 0 ||
    teamItems.value.length > 0 ||
    flowItems.value.length > 0 ||
    toolItems.value.length > 0 ||
    standaloneAgentItems.value.length > 0,
);

interface FlatSearchHit {
  recipient: Recipient;
  logoSrc: string;
  badge: string;
  badgeTone: 'default' | 'rec' | 'team' | 'flow';
  meta: string;
  disabled: boolean;
}

const searchResults = computed<FlatSearchHit[]>(() => {
  const q = trimmedQuery.value;
  if (!q) return [];
  const hits: FlatSearchHit[] = [];
  const seen = new Set<string>();
  const pushHit = (hit: FlatSearchHit) => {
    const refKey = recipientRef(hit.recipient);
    if (seen.has(refKey)) return;
    seen.add(refKey);
    hits.push(hit);
  };

  if (
    spiritItem.value &&
    (spiritItem.value.recipient.name.toLowerCase().includes(q) ||
      spiritItem.value.recipient.key.toLowerCase().includes(q) ||
      t('chat.to.spirit').toLowerCase().includes(q))
  ) {
    pushHit({
      recipient: spiritItem.value.recipient,
      logoSrc: '',
      badge: t('chat.to.default'),
      badgeTone: 'default',
      meta: t('chat.to.status.ready'),
      disabled: false,
    });
  }

  const toolLabel = t('taskBoard.createDialog.pickerTabTool').toLowerCase();
  for (const tl of toolItems.value) {
    if (
      tl.recipient.name.toLowerCase().includes(q) ||
      tl.recipient.key.toLowerCase().includes(q) ||
      'tool cli'.includes(q) ||
      toolLabel.includes(q)
    ) {
      pushHit({
        recipient: props.project ? { ...tl.recipient, project: props.project } : tl.recipient,
        logoSrc: tl.logoSrc,
        badge: tl.recommended ? t('chat.to.recommended') : '',
        badgeTone: 'rec',
        meta: t(`chat.to.status.${tl.statusKey}`),
        disabled: tl.busy,
      });
    }
  }

  const teamLabel = t('taskBoard.createDialog.pickerTabTeam').toLowerCase();
  for (const tm of teamItems.value) {
    if (
      tm.recipient.name.toLowerCase().includes(q) ||
      tm.recipient.key.toLowerCase().includes(q) ||
      tm.overview.toLowerCase().includes(q) ||
      'team'.includes(q) ||
      teamLabel.includes(q)
    ) {
      pushHit({
        recipient: tm.recipient,
        logoSrc: '',
        badge: teamModeLabel(tm.modeKey),
        badgeTone: 'team',
        meta:
          tm.memberCount > 0
            ? t('taskBoard.createDialog.pickerPeopleCount', { n: tm.memberCount })
            : t('taskBoard.dispatch.team'),
        disabled: false,
      });
    }
  }

  const flowLabel = `${t('taskBoard.createDialog.pickerTabFlow')} ${t('taskBoard.createDialog.pickerFlowTag')}`.toLowerCase();
  for (const fl of flowItems.value) {
    if (
      fl.recipient.name.toLowerCase().includes(q) ||
      fl.recipient.key.toLowerCase().includes(q) ||
      fl.description.toLowerCase().includes(q) ||
      'flow workflow'.includes(q) ||
      flowLabel.includes(q)
    ) {
      pushHit({
        recipient: fl.recipient,
        logoSrc: '',
        badge: fl.hasApproval
          ? t('taskBoard.createDialog.pickerFlowApproval')
          : t('taskBoard.createDialog.pickerFlowTag'),
        badgeTone: 'flow',
        meta: fl.stepCount > 0 ? t('taskBoard.createDialog.pickerFlowSteps', { n: fl.stepCount }) : '',
        disabled: false,
      });
    }
  }

  for (const co of companyItems.value) {
    const coMatch = co.name.toLowerCase().includes(q);
    if (
      co.ceo &&
      (coMatch || co.ceo.recipient.name.toLowerCase().includes(q) || co.ceo.recipient.key.toLowerCase().includes(q))
    ) {
      pushHit({
        recipient: co.ceo.recipient,
        logoSrc: '',
        badge: t('taskBoard.createDialog.pickerPickCeo'),
        badgeTone: 'rec',
        meta: co.name,
        disabled: false,
      });
    }
    for (const dept of co.depts) {
      const deptMatch = dept.name.toLowerCase().includes(q);
      if (
        dept.lead &&
        (deptMatch ||
          dept.lead.recipient.name.toLowerCase().includes(q) ||
          dept.lead.recipient.key.toLowerCase().includes(q))
      ) {
        pushHit({
          recipient: dept.lead.recipient,
          logoSrc: '',
          badge: t('taskBoard.createDialog.pickerDeptLeadTag'),
          badgeTone: 'rec',
          meta: `${co.name} · ${dept.name}`,
          disabled: false,
        });
      }
      for (const mem of dept.members) {
        if (
          deptMatch ||
          mem.recipient.name.toLowerCase().includes(q) ||
          mem.recipient.key.toLowerCase().includes(q) ||
          mem.position.toLowerCase().includes(q)
        ) {
          pushHit({
            recipient: mem.recipient,
            logoSrc: '',
            badge: '',
            badgeTone: 'default',
            meta: `${dept.name}`,
            disabled: false,
          });
        }
      }
    }
  }

  for (const peer of standaloneAgentItems.value) {
    if (peer.recipient.name.toLowerCase().includes(q) || peer.recipient.key.toLowerCase().includes(q)) {
      pushHit({
        recipient: peer.recipient,
        logoSrc: '',
        badge: '',
        badgeTone: 'default',
        meta: t('taskBoard.dispatch.agent'),
        disabled: false,
      });
    }
  }

  return hits.slice(0, 48);
});

watch(trimmedQuery, () => {
  flatActiveIdx.value = 0;
  closeFlyoutNow();
});

function switchTab(next: PickerTabKey) {
  activeTab.value = next;
  closeFlyoutNow();
  if (scrollEl.value) scrollEl.value.scrollTop = 0;
}

function teamModeLabel(modeKey: TeamModeKey): string {
  return t(`taskBoard.createDialog.pickerTeamMode.${modeKey}`);
}

function isSpiritRecipient(r: Recipient): boolean {
  if (r.kind !== 'agent') return false;
  if (r.key === SPIRIT_AGENT_KEY || r.key === 'spirit') return true;
  return Boolean(spiritItem.value && r.id === spiritItem.value.recipient.id);
}

function isSelected(r: Recipient): boolean {
  if (!props.selectedKey) return false;
  if (props.selectedKey === 'spirit' && isSpiritRecipient(r)) return true;
  return recipientRef(r) === props.selectedKey;
}

function isDeptSelected(dept: CatalogDeptItem): boolean {
  if (!props.selectedKey) return false;
  if (dept.lead && recipientRef(dept.lead.recipient) === props.selectedKey) return true;
  return dept.members.some((m) => recipientRef(m.recipient) === props.selectedKey);
}

function toolHoverText(tool: CatalogToolItem): string {
  const parts = [t(`chat.to.status.${tool.statusKey}`)];
  const q = quotaText(tool.raw, t);
  if (q) parts.push(q);
  return parts.join(' · ');
}

function initialOf(name: string): string {
  const ch = Array.from(name.trim())[0];
  return ch ? ch.toUpperCase() : '?';
}

function markLogoBroken(key: string) {
  if (!key) return;
  brokenLogos.value = { ...brokenLogos.value, [key]: true };
}

function openDeptFlyout(dept: CatalogDeptItem, event: Event) {
  cancelCloseFlyout();
  activeDept.value = dept;
  const el = event.currentTarget as HTMLElement | null;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  const flyoutW = 264;
  const flyoutMaxH = 330;
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1280;
  const vh = typeof window !== 'undefined' ? window.innerHeight : 800;

  let nextX = rect.right + 6;
  if (nextX + flyoutW > vw - 12) {
    nextX = Math.max(12, rect.left - flyoutW - 6);
  }
  const nextY = Math.max(12, Math.min(rect.top - 8, vh - flyoutMaxH - 12));
  flyoutPos.x = Math.round(nextX);
  flyoutPos.y = Math.round(nextY);
}

function onDeptRowClick(dept: CatalogDeptItem, event: Event) {
  if (dept.lead) {
    selectRecipient(dept.lead.recipient);
    return;
  }
  if (dept.members.length === 1 && dept.members[0]) {
    selectRecipient(dept.members[0].recipient);
    return;
  }
  openDeptFlyout(dept, event);
}

function cancelCloseFlyout() {
  if (closeFlyoutTimer) {
    clearTimeout(closeFlyoutTimer);
    closeFlyoutTimer = null;
  }
}

function scheduleCloseFlyout() {
  cancelCloseFlyout();
  closeFlyoutTimer = setTimeout(() => {
    closeFlyoutTimer = null;
    activeDept.value = null;
  }, 150);
}

function closeFlyoutNow() {
  cancelCloseFlyout();
  activeDept.value = null;
}

function selectTool(tool: CatalogToolItem) {
  if (tool.busy) return;
  const chosenProject = props.project || tool.recipient.project || catalog.value?.defaultProject || '';
  selectRecipient({ ...tool.recipient, project: chosenProject });
}

function selectRecipient(r: Recipient) {
  closeFlyoutNow();
  emit('pick', r);
}

function moveFlat(step: number) {
  const n = searchResults.value.length;
  if (!n) return;
  flatActiveIdx.value = (flatActiveIdx.value + step + n) % n;
}

function pickFlatActive() {
  if (trimmedQuery.value) {
    const hit = searchResults.value[flatActiveIdx.value];
    if (hit && !hit.disabled) selectRecipient(hit.recipient);
    return;
  }
  if (spiritItem.value) {
    selectRecipient(spiritItem.value.recipient);
  }
}

function focusSearch() {
  query.value = '';
  activeTab.value = 'all';
  closeFlyoutNow();
  void Promise.all([ensureCatalog(), ensureRecipients()]);
  if (props.autofocus) {
    void nextTick(() => searchInputEl.value?.focus());
  }
}

onMounted(() => {
  focusSearch();
});

onUnmounted(() => {
  closeFlyoutNow();
});

defineExpose({ focusSearch, closeFlyoutNow });
</script>

<style scoped>
.tap-root {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  width: min(388px, 90vw);
  padding: var(--nt-space-2);
}

.tap-search {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  height: 32px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-field-border);
  border-radius: var(--nt-radius-m);
  background: var(--nt-data-inset);
  transition: border-color var(--nt-transition);
}

.tap-search:focus-within {
  border-color: var(--nt-accent);
}

.tap-search__icon {
  flex: none;
  color: var(--nt-text-3);
}

.tap-search__input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-0);
  font: inherit;
  font-size: var(--nt-fs-caption);
  outline: none;
}

.tap-search__input::placeholder {
  color: var(--nt-text-3);
}

/* ══ 单行五维分类筛选胶囊 ══ */
.tap-tabs {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 4px;
  overflow-x: auto;
  scrollbar-width: none;
}

.tap-tabs::-webkit-scrollbar {
  display: none;
}

.tap-tab {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.tap-tab:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.tap-tab:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
}

.tap-tab--on {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-weight: 600;
}

.tap-tab__cnt {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tap-tab--on .tap-tab__cnt {
  color: var(--nt-accent);
}

.tap-scroll {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  max-height: min(428px, 66vh);
  overflow-y: auto;
  padding-right: 2px;
}

.tap-note {
  margin: var(--nt-space-2) 0;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
  text-align: center;
}

.tap-note--danger {
  color: var(--nt-danger);
}

.tap-sec {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
}

.tap-sec__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 var(--nt-space-1);
}

.tap-sec__title {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  font-weight: 500;
}

.tap-sec__count {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.tap-list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
}

.tap-card {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  width: 100%;
  min-height: 36px;
  padding: var(--nt-space-1) var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  color: var(--nt-text-1);
  font: inherit;
  font-size: var(--nt-fs-caption);
  text-align: left;
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.tap-card:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.tap-card:hover:not(:disabled) {
  border-color: var(--nt-accent-border);
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.tap-card--spirit {
  min-height: 40px;
  border-color: var(--nt-border-1);
}

.tap-card--on {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.tap-card--disabled {
  opacity: 48%;
  cursor: not-allowed;
}

.tap-avatar {
  flex: none;
  width: 24px;
  height: 24px;
  border-radius: var(--nt-radius-s);
}

.tap-avatar--sm {
  width: 20px;
  height: 20px;
}

.tap-avatar--img {
  object-fit: cover;
}

.tap-avatar--spirit,
.tap-avatar--letter {
  display: inline-grid;
  place-items: center;
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
}

.tap-avatar--team {
  display: inline-grid;
  place-items: center;
  background: color-mix(in srgb, var(--nt-ai) 16%, transparent);
  color: var(--nt-ai);
}

.tap-avatar--flow {
  display: inline-grid;
  place-items: center;
  background: color-mix(in srgb, var(--nt-warn) 16%, transparent);
  color: var(--nt-warn);
}

.tap-card__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.tap-card__title-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-1);
  min-width: 0;
}

.tap-card__name {
  overflow: hidden;
  color: var(--nt-text-0);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tap-tag {
  flex: none;
  padding: 1px var(--nt-space-1);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-data-inset);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.35;
}

.tap-tag--rec {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.tap-tag--team {
  border-color: color-mix(in srgb, var(--nt-ai) 38%, transparent);
  background: color-mix(in srgb, var(--nt-ai) 14%, transparent);
  color: var(--nt-ai);
}

.tap-tag--flow {
  border-color: color-mix(in srgb, var(--nt-warn) 38%, transparent);
  background: color-mix(in srgb, var(--nt-warn) 14%, transparent);
  color: var(--nt-warn);
}

.tap-more-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  height: 28px;
  padding: 0 var(--nt-space-2);
  border: 1px dashed var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-micro);
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.tap-more-btn:hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-tile-hover);
  color: var(--nt-accent);
}

.tap-status {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 5px;
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
}

.tap-status--ok {
  color: var(--nt-success);
}

.tap-status--watch {
  color: var(--nt-warn);
}

.tap-status--alert {
  color: var(--nt-danger);
}

.tap-status--off {
  color: var(--nt-text-3);
}

.tap-dot {
  width: 6px;
  height: 6px;
  border-radius: var(--nt-radius-pill);
  background: currentcolor;
}

.tap-check {
  flex: none;
  color: var(--nt-accent);
}

.tap-sub-meta {
  flex: none;
  max-width: 112px;
  overflow: hidden;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tap-companies {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.tap-co {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-m);
  background: color-mix(in srgb, var(--nt-data-inset) 68%, transparent);
}

.tap-co__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-height: 26px;
}

.tap-co__title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.tap-co__dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-accent);
}

.tap-co__dot--media {
  background: var(--nt-warn);
}

.tap-co__dot--game {
  background: var(--nt-ai);
}

.tap-co__dot--health {
  background: var(--nt-success);
}

.tap-co__name {
  overflow: hidden;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tap-ceo-chip {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg);
  color: var(--nt-text-1);
  font: inherit;
  font-size: var(--nt-fs-micro);
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.tap-ceo-chip:hover {
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
}

.tap-ceo-chip--on {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.tap-depts {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.tap-dept-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  width: 100%;
  height: 30px;
  padding: 0 var(--nt-space-2);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-1);
  font: inherit;
  font-size: var(--nt-fs-caption);
  text-align: left;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.tap-dept-row:hover,
.tap-dept-row--hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.tap-dept-row--on {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.tap-dept-row__name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tap-dept-row__right {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  color: var(--nt-text-3);
}

.tap-dept-row__cnt {
  font-size: var(--nt-fs-micro);
}

.tap-dept-row__arrow {
  color: var(--nt-text-3);
}

.tap-peer-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-1);
}

.tap-card--peer {
  min-height: 32px;
  padding: 4px var(--nt-space-2);
}

.tap-card--peer .tap-card__name {
  flex: 1;
  font-weight: 500;
}
</style>

<style>
.tap-flyout {
  position: fixed;
  z-index: 9500;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  width: 264px;
  max-height: 332px;
  padding: var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-l);
  background: var(--nt-data-raised);
  box-shadow: var(--nt-shadow-depth);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
}

.tap-flyout__head {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 2px var(--nt-space-1) var(--nt-space-1);
  border-bottom: 1px solid var(--nt-border-0);
}

.tap-flyout__title {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.tap-flyout__co {
  overflow: hidden;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tap-flyout__scroll {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  overflow-y: auto;
  padding-right: 2px;
}

.tap-flyout__sub {
  margin-top: var(--nt-space-1);
  padding: 0 var(--nt-space-1);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}
</style>
