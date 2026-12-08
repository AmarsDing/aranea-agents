<template>
  <q-page class="app-standard-page cap-page skill-detail-page">
    <AppStatePanel v-if="loadingSkill && !skill" variant="loading" :rows="6" />

    <AppStatePanel
      v-else-if="skillError"
      variant="error"
      :title="skillError"
      action-label="返回列表"
      action-icon="arrow_back"
      @action="goBack"
    />

    <template v-else-if="skill">
      <!-- 页头：左侧名称状态 + 中间简介/标签/声明工具 + 右侧单行操作组 -->
      <header class="skill-detail__head">
        <div class="skill-detail__head-left">
          <q-btn flat dense round icon="arrow_back" aria-label="返回技能列表" @click="goBack">
            <q-tooltip>返回技能列表</q-tooltip>
          </q-btn>
          <span class="cap-card__icon" aria-hidden="true">
            <q-icon name="school" size="18px" />
          </span>
          <div class="skill-detail__identity">
            <div class="skill-detail__title-row">
              <h1 class="skill-detail__title">{{ skill.name }}</h1>
              <span class="cap-tag" :class="statusTagClass(skill.status)">
                {{ statusLabel(skill.status) }}
              </span>
              <span class="skill-detail__enabled-pill">
                <span class="cap-dot" :class="skill.enabled ? 'cap-dot--ok' : 'cap-dot--off'" aria-hidden="true" />
                {{ skill.enabled ? '已启用' : '已停用' }}
              </span>
              <span v-if="skill.current_version?.version" class="cap-tag cap-mono">
                v{{ skill.current_version.version }}
              </span>
            </div>
            <div class="skill-detail__sub">
              <button
                type="button"
                class="skill-detail__slug cap-mono"
                title="点击复制 Slug"
                @click="copyText(skill.slug, '已复制 Slug')"
              >
                {{ skill.slug }}
              </button>
              <span aria-hidden="true">·</span>
              <span>{{ originLabel(skill.sync_origin) }}</span>
              <span aria-hidden="true">·</span>
              <span class="cap-mono">更新 {{ formatDate(skill.updated_at) }}</span>
            </div>
          </div>
        </div>

        <div
          v-if="skill.description || skill.tags?.length || parsedFrontmatter.tools.length"
          class="skill-detail__head-summary"
        >
          <p v-if="skill.description" class="skill-detail__head-desc">
            {{ skill.description }}
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="460px">
              {{ skill.description }}
            </q-tooltip>
          </p>
          <div v-if="skill.tags?.length || parsedFrontmatter.tools.length" class="skill-detail__head-pills">
            <span v-for="tag in skill.tags" :key="`tag-${tag.name}`" class="cap-tag cap-tag--pending">
              {{ tag.name }}
            </span>
            <span
              v-if="skill.tags?.length && parsedFrontmatter.tools.length"
              class="skill-detail__head-sep"
              aria-hidden="true"
            />
            <span
              v-for="tool in parsedFrontmatter.tools.slice(0, 6)"
              :key="`tool-${tool}`"
              class="cap-tag cap-mono"
            >
              {{ tool }}
            </span>
            <span v-if="parsedFrontmatter.tools.length > 6" class="cap-tag cap-mono">
              +{{ parsedFrontmatter.tools.length - 6 }}
              <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="360px">
                声明工具：{{ parsedFrontmatter.tools.join(', ') }}
              </q-tooltip>
            </span>
          </div>
        </div>

        <div class="skill-detail__actions">
          <q-btn
            v-if="skill.permissions?.can_toggle_enabled"
            flat
            dense
            round
            :icon="skill.enabled ? 'pause_circle_outline' : 'play_circle_outline'"
            :aria-label="skill.enabled ? '停用技能' : '启用技能'"
            :loading="toggling"
            @click="toggleEnabled"
          >
            <q-tooltip>{{ skill.enabled ? '停用此技能' : '启用此技能' }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="skill.status === 'draft'"
            unelevated
            dense
            round
            color="primary"
            icon="publish"
            aria-label="发布并启用技能"
            :loading="publishing"
            @click="publishSkill"
          >
            <q-tooltip>发布并启用此技能</q-tooltip>
          </q-btn>
          <q-btn
            :unelevated="skill.status !== 'draft'"
            :flat="skill.status === 'draft'"
            dense
            round
            :color="skill.status !== 'draft' ? 'primary' : undefined"
            icon="edit_note"
            aria-label="编辑目录文件"
            @click="openEditor('')"
          >
            <q-tooltip>编辑 Skill 目录文件</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            aria-label="刷新技能详情"
            :loading="loadingSkill || loadingHealth || loadingVersions"
            @click="refreshAll"
          >
            <q-tooltip>刷新技能详情与运行数据</q-tooltip>
          </q-btn>
        </div>
      </header>

      <!-- 统一单行关键指标条（合并健康度与调用统计，0 调用时中性显示 — 不误报红字） -->
      <CapStats :stats="detailStats" label="技能运行与健康指标" @pick="onPickStat" />

      <div v-if="healthError" class="cap-note cap-note--alert" role="alert">
        <q-icon name="error_outline" size="16px" aria-hidden="true" />
        <span class="cap-note__body">健康数据加载失败：{{ healthError }}</span>
        <q-btn flat dense no-caps no-wrap size="sm" label="重试" @click="loadHealth" />
      </div>

      <!-- 左侧属性/目录文件/版本历史轨 + 右侧 SKILL.md 独立滚动内容区（整页不滚动） -->
      <div class="skill-detail__grid">
        <!-- 左侧信息轨（独立内部滚动） -->
        <aside class="skill-detail__rail" aria-label="技能属性与目录文件">
          <!-- 属性概览 -->
          <section class="cap-section skill-detail__meta-card">
            <h2 class="cap-section__title">属性概览</h2>
            <dl class="skill-detail__kv">
              <div class="skill-detail__kv-row">
                <dt>标识 (Slug)</dt>
                <dd class="cap-mono" :title="skill.slug">{{ skill.slug }}</dd>
              </div>
              <div class="skill-detail__kv-row">
                <dt>来源</dt>
                <dd>{{ originLabel(skill.sync_origin) }}</dd>
              </div>
              <div v-if="parsedFrontmatter.trustLevel" class="skill-detail__kv-row">
                <dt>信任等级</dt>
                <dd class="cap-mono">{{ parsedFrontmatter.trustLevel }}</dd>
              </div>
              <div class="skill-detail__kv-row">
                <dt>可见 Agent</dt>
                <dd class="cap-mono">
                  {{ skill.visible_agent_count == null ? '—' : `${skill.visible_agent_count} 个` }}
                </dd>
              </div>
              <div class="skill-detail__kv-row">
                <dt>最近调用</dt>
                <dd class="cap-mono">{{ formatDate(skill.last_invoked_at) }}</dd>
              </div>
              <div v-if="skill.last_agent_display_name" class="skill-detail__kv-row">
                <dt>最近调用者</dt>
                <dd>{{ skill.last_agent_display_name }}</dd>
              </div>
              <div class="skill-detail__kv-row">
                <dt>创建时间</dt>
                <dd class="cap-mono">{{ formatDate(skill.created_at) }}</dd>
              </div>
              <div class="skill-detail__kv-row">
                <dt>更新时间</dt>
                <dd class="cap-mono">{{ formatDate(skill.updated_at) }}</dd>
              </div>
            </dl>
          </section>

          <!-- 目录文件速览（点击任一文件直接打开编辑器并定位） -->
          <section class="cap-section skill-detail__files-card">
            <div class="skill-versions-panel__head">
              <div class="skill-versions-panel__title-row">
                <h2 class="cap-section__title">目录文件</h2>
                <span class="skill-versions-panel__count cap-mono">{{ files.length }}</span>
              </div>
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="open_in_new"
                aria-label="打开文件编辑器"
                @click="openEditor('')"
              >
                <q-tooltip>打开文件编辑器管理全部文件</q-tooltip>
              </q-btn>
            </div>

            <div v-if="filesError" class="cap-note cap-note--alert" role="alert">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <span class="cap-note__body">{{ filesError }}</span>
            </div>
            <div v-else-if="loadingFiles && files.length === 0" class="skill-versions-panel__empty">加载中…</div>
            <div v-else-if="files.length === 0" class="skill-versions-panel__empty">暂无关联文件</div>
            <ul v-else class="skill-detail__file-list" role="list">
              <li v-for="file in files" :key="file.path">
                <button
                  type="button"
                  class="skill-detail__file-btn"
                  :title="`编辑 ${file.path}`"
                  @click="openEditor(file.path)"
                >
                  <q-icon :name="fileIcon(file.language)" size="16px" class="skill-detail__file-icon" aria-hidden="true" />
                  <span class="skill-detail__file-text">
                    <span class="skill-detail__file-name">{{ file.name }}</span>
                    <span v-if="file.path !== file.name" class="skill-detail__file-path cap-mono">{{ file.path }}</span>
                  </span>
                  <span class="skill-detail__file-size cap-mono">{{ formatBytes(file.size) }}</span>
                </button>
              </li>
            </ul>
          </section>

          <!-- 版本历史 -->
          <SkillVersionsCard
            :versions="versions"
            :loading="loadingVersions"
            :error="versionsError"
            :can-rollback="skill.status === 'published' && Boolean(skill.permissions?.can_edit)"
            :rolling-id="rollingId"
            @refresh="loadVersions"
            @rollback="rollbackVersion"
          />
        </aside>

        <!-- 右侧主内容区（SKILL.md 头部固定，正文区独立滚动） -->
        <div class="skill-detail__main">
          <section class="cap-section skill-detail__doc" aria-label="技能正文">
            <div class="skill-detail__doc-head">
              <div class="skill-detail__doc-title-group">
                <q-icon name="description" size="18px" class="skill-detail__doc-icon" aria-hidden="true" />
                <h2 class="cap-section__title cap-mono">SKILL.md</h2>
                <span v-if="bodyLineCount > 0" class="skill-detail__doc-meta cap-mono">
                  {{ bodyLineCount }} 行 · {{ bodyMarkdown.length }} 字符
                </span>
              </div>

              <div class="skill-detail__doc-actions">
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  :icon="copiedBody ? 'check' : 'content_copy'"
                  :aria-label="copiedBody ? '已复制 SKILL.md' : '复制 SKILL.md'"
                  :disable="!bodyMarkdown"
                  @click="copyBody"
                >
                  <q-tooltip>{{ copiedBody ? '已复制 SKILL.md' : '复制 SKILL.md 全文' }}</q-tooltip>
                </q-btn>
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  icon="edit"
                  aria-label="编辑 SKILL.md"
                  @click="openEditor('SKILL.md')"
                >
                  <q-tooltip>编辑 SKILL.md</q-tooltip>
                </q-btn>
              </div>
            </div>

            <div v-if="!bodyMarkdown" class="skill-detail__doc-empty">暂无 SKILL.md 正文内容</div>
            <div v-else class="skill-detail__doc-surface">
              <!-- eslint-disable-next-line vue/no-v-html -- DOMPurify sanitized via renderChatMarkdown -->
              <article class="skill-detail__markdown" @click="onMarkdownClick" v-html="renderedMarkdown" />
            </div>
          </section>
        </div>
      </div>

      <SkillEditorDialog
        v-model="editorOpen"
        :skill="skill"
        :initial-file-path="editorInitialFile"
        :list-skill-files="listSkillFiles"
        :read-skill-file="readSkillFile"
        :update-skill-file="updateSkillFile"
        :notify="notify"
        :confirm="confirm"
        @saved="onFileSaved"
      />
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useRoute } from 'vue-router';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import CapStats from '../components/capability/CapStats.vue';
import type { CapStat, CapTone } from '../components/capability/capTypes';
import SkillEditorDialog from '../components/skills/SkillEditorDialog.vue';
import SkillVersionsCard from '../components/skills/SkillVersionsCard.vue';
import { renderChatMarkdown } from '../features/chat/chatMessageMarkdown';
import { useSkillDetailPage } from '../features/skills/useSkillDetailPage';

const route = useRoute();
const skillId = route.params.skillId as string;

const {
  skill,
  health,
  versions,
  files,
  bodyMarkdown,
  loadingSkill,
  loadingHealth,
  loadingVersions,
  loadingFiles,
  rollingId,
  toggling,
  publishing,
  skillError,
  healthError,
  versionsError,
  filesError,
  editorOpen,
  editorInitialFile,
  loadHealth,
  loadVersions,
  refreshAll,
  toggleEnabled,
  publishSkill,
  rollbackVersion,
  openEditor,
  onFileSaved,
  listSkillFiles,
  readSkillFile,
  updateSkillFile,
  notify,
  confirm,
  goBack,
} = useSkillDetailPage(skillId);

const copiedBody = ref(false);
let copyResetTimer: ReturnType<typeof setTimeout> | null = null;

interface ParsedFrontmatter {
  tools: string[];
  trustLevel: string;
  body: string;
}

const parsedFrontmatter = computed<ParsedFrontmatter>(() => {
  const raw = bodyMarkdown.value || '';
  const match = raw.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/);
  if (!match) {
    return { tools: [], trustLevel: '', body: raw };
  }
  const yamlBlock = match[1] ?? '';
  const body = (match[2] ?? '').trimStart();

  let tools: string[] = [];
  const toolsInline = yamlBlock.match(/^tools:\s*\[([\s\S]*?)\]/m);
  if (toolsInline?.[1]) {
    tools = toolsInline[1]
      .split(',')
      .map((s) => s.trim().replace(/^['"]|['"]$/g, ''))
      .filter(Boolean);
  }
  const trustMatch = yamlBlock.match(/^trust_level:\s*([^\r\n#]+)/m);
  const trustLevel = trustMatch?.[1]?.trim().replace(/^['"]|['"]$/g, '') ?? '';

  return { tools, trustLevel, body };
});

const renderedMarkdown = computed(() => renderChatMarkdown(parsedFrontmatter.value.body || bodyMarkdown.value || ''));

const bodyLineCount = computed(() => {
  if (!bodyMarkdown.value) return 0;
  return bodyMarkdown.value.split(/\r?\n/).length;
});

function rateTone(rate: number): CapTone {
  if (rate >= 0.95) return 'ok';
  if (rate >= 0.8) return 'watch';
  return 'alert';
}

function hitRateTone(rate: number): CapTone {
  if (rate >= 0.7) return 'ok';
  if (rate >= 0.4) return 'watch';
  return 'alert';
}

function latencyTone(ms: number): CapTone {
  if (ms <= 1000) return 'ok';
  if (ms <= 5000) return 'watch';
  return 'alert';
}

const detailStats = computed<CapStat[]>(() => {
  const s = skill.value;
  const h = health.value;
  const total7d = h?.total_invocations_7d ?? 0;
  const total30d = h?.total_invocations_30d ?? 0;
  const hasInvocations = total7d > 0 || total30d > 0;

  let healthLabel = '待观测';
  let healthTone: CapTone = 'off';
  if (h && hasInvocations) {
    const r = total7d > 0 ? h.success_rate_7d : h.success_rate_30d;
    if (r >= 0.95) {
      healthLabel = '健康';
      healthTone = 'ok';
    } else if (r >= 0.8) {
      healthLabel = '波动';
      healthTone = 'watch';
    } else {
      healthLabel = '异常';
      healthTone = 'alert';
    }
  }

  const p95_7d = h?.p95_duration_ms_7d ?? 0;
  const p95_30d = h?.p95_duration_ms_30d ?? 0;
  const avgMs = s?.avg_duration_ms ?? 0;
  const primaryLatency = p95_7d > 0 ? p95_7d : avgMs > 0 ? avgMs : 0;

  return [
    {
      key: 'invocations',
      label: '累计调用',
      value: s?.invoke_count ?? 0,
      sub: `近 7d ${s?.usage_count_7d ?? 0} 次`,
      subMono: true,
    },
    {
      key: 'rate7d',
      label: '7d 成功率',
      value: total7d > 0 && h ? formatPercent(h.success_rate_7d) : '—',
      tone: total7d > 0 && h ? rateTone(h.success_rate_7d) : undefined,
      sub: total7d > 0 && h ? `${h.success_count_7d}/${total7d}` : '暂无调用',
      subMono: true,
    },
    {
      key: 'rate30d',
      label: '30d 成功率',
      value: total30d > 0 && h ? formatPercent(h.success_rate_30d) : '—',
      tone: total30d > 0 && h ? rateTone(h.success_rate_30d) : undefined,
      sub: s ? `成 ${s.success_count} · 败 ${s.failure_count}` : undefined,
      subMono: true,
    },
    {
      key: 'latency',
      label: p95_7d > 0 ? '7d P95 延迟' : '平均耗时',
      value: primaryLatency > 0 ? formatDuration(primaryLatency) : '—',
      tone: primaryLatency > 0 ? latencyTone(primaryLatency) : undefined,
      sub: p95_30d > 0 ? `30d P95 ${formatDuration(p95_30d)}` : '无延迟样本',
      subMono: true,
    },
    {
      key: 'route',
      label: '7d 路由命中',
      value: h && h.routed_count_7d > 0 ? formatPercent(h.route_hit_rate_7d) : '—',
      tone: h && h.routed_count_7d > 0 ? hitRateTone(h.route_hit_rate_7d) : undefined,
      sub: h && h.routed_count_7d > 0 ? `${h.loaded_count_7d}/${h.routed_count_7d}` : '暂无路由',
      subMono: true,
    },
    {
      key: 'health',
      label: '健康状态',
      value: healthLabel,
      tone: healthTone,
      hint: '点击刷新健康数据',
      clickable: true,
    },
  ];
});

function onPickStat(key: string) {
  if (key === 'health') {
    void loadHealth();
  }
}

function statusLabel(status?: string): string {
  if (status === 'published') return '已发布';
  if (status === 'draft') return '草稿';
  if (status === 'archived') return '已归档';
  return status || '未知';
}

function statusTagClass(status?: string): string {
  if (status === 'published') return 'cap-tag--ok';
  if (status === 'draft') return 'cap-tag--watch';
  return '';
}

function originLabel(origin?: string): string {
  if (origin === 'filesystem') return '本地目录';
  if (origin === 'import') return 'ZIP 导入';
  if (origin === 'manual') return '手动创建';
  return origin || '—';
}

function formatDate(value?: string) {
  if (!value) return '—';
  return new Date(value).toLocaleString();
}

function formatPercent(value: number): string {
  if (value === 0) return '0%';
  return `${(value * 100).toFixed(1)}%`;
}

function formatDuration(value?: number | null) {
  if (value === undefined || value === null || value === 0) return '—';
  if (value < 1000) return `${Math.round(value)}ms`;
  return `${(value / 1000).toFixed(1)}s`;
}

function formatBytes(size?: number): string {
  if (!size || size <= 0) return '0 B';
  if (size < 1024) return `${size} B`;
  return `${(size / 1024).toFixed(1)} KB`;
}

function fileIcon(language: string) {
  return language === 'markdown'
    ? 'description'
    : language === 'python'
      ? 'data_object'
      : language === 'javascript' || language === 'typescript'
        ? 'code'
        : 'insert_drive_file';
}

function copyText(text: string, message: string) {
  if (!text || !navigator.clipboard?.writeText) return;
  void navigator.clipboard
    .writeText(text)
    .then(() => notify({ type: 'positive', message }))
    .catch(() => {});
}

function copyBody() {
  if (!bodyMarkdown.value || !navigator.clipboard?.writeText) return;
  void navigator.clipboard
    .writeText(bodyMarkdown.value)
    .then(() => {
      copiedBody.value = true;
      if (copyResetTimer) clearTimeout(copyResetTimer);
      copyResetTimer = setTimeout(() => {
        copiedBody.value = false;
      }, 1800);
    })
    .catch(() => {});
}

function onMarkdownClick(event: MouseEvent) {
  const target = event.target as HTMLElement | null;
  if (!target) return;
  const copyBtn = target.closest<HTMLElement>('.code-block__copy');
  if (copyBtn) {
    const code = copyBtn.closest('.code-block')?.querySelector('pre code')?.textContent ?? '';
    if (code && navigator.clipboard?.writeText) {
      void navigator.clipboard
        .writeText(code)
        .then(() => notify({ type: 'positive', message: '已复制代码块' }))
        .catch(() => {});
    }
    return;
  }
  const expandHint = target.closest<HTMLElement>('.code-block__collapsed-hint, .code-block__collapse-hint');
  if (expandHint) {
    const block = expandHint.closest<HTMLElement>('.code-block');
    const body = block?.querySelector<HTMLElement>('.code-block__body');
    const collapsedHint = block?.querySelector<HTMLElement>('.code-block__collapsed-hint');
    const collapseHint = block?.querySelector<HTMLElement>('.code-block__collapse-hint');
    if (body && collapsedHint && collapseHint) {
      const opening = body.style.display === 'none';
      body.style.display = opening ? 'block' : 'none';
      collapsedHint.style.display = opening ? 'none' : 'block';
      collapseHint.style.display = opening ? 'block' : 'none';
      block?.classList.toggle('code-block--collapsed', !opening);
    }
  }
}

onBeforeUnmount(() => {
  if (copyResetTimer) {
    clearTimeout(copyResetTimer);
    copyResetTimer = null;
  }
});
</script>
