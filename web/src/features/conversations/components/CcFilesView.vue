<template>
  <!--
    任务详情 › 资料工作台（与「工作台 › 资料」同源统一）：
    - 顶栏：工作空间/目录选择 · 面包屑 · 搜索 · 刷新 · 去「资料」页打开 · 全屏切换
    - 左栏（可左右拖动）：完整「工作目录」文档列表，点击右侧文档时自动定位并高亮到所在目录位置
    - 中栏（主内容区）：点击任一文档即在此渲染内容（工作目录复用 LibraryPreview；会话产物复用 ArtifactPreview），支持「引用到对话」
    - 右栏（可左右拖动）：上方「交给 AI 的文档」 + 下方「AI 产出 / 更改文档」
  -->
  <div
    ref="rootEl"
    class="cc-fwb"
    :class="{ 'cc-fwb--full': fullscreen, 'cc-fwb--resizing': resizingSide !== null }"
    :style="gridStyle"
    :role="fullscreen ? 'dialog' : undefined"
    :aria-modal="fullscreen ? 'true' : undefined"
  >
    <!-- 顶栏：工作空间切换 + 目录面包屑 + 搜索 + 全屏 -->
    <header class="cc-fwb__bar">
      <div class="cc-fwb__ws">
        <button type="button" class="cc-ws-pill cc-ws-pill--bound" :aria-label="t('cc.workspace.pick')">
          <q-icon name="folder_open" size="14px" aria-hidden="true" />
          <span class="ellipsis">{{ activeLibrary?.name || t('cc.workspace.choose') }}</span>
          <q-icon name="expand_more" size="14px" aria-hidden="true" />
          <q-menu anchor="bottom left" self="top left" :offset="[0, 6]" class="cc-ws-menu">
            <q-list dense class="cc-ws-menu__list">
              <template v-if="mineLibraries.length">
                <q-item-label header class="cc-ws-menu__grp">{{ t('library.space.mine') }}</q-item-label>
                <q-item
                  v-for="lib in mineLibraries"
                  :key="lib.id"
                  v-close-popup
                  clickable
                  :active="lib.id === activeLibId"
                  @click="pickLibrary(lib)"
                >
                  <q-item-section avatar><q-icon name="inventory_2" size="16px" /></q-item-section>
                  <q-item-section>
                    <q-item-label>{{ lib.name }}</q-item-label>
                    <q-item-label v-if="lib.root_path" caption class="cc-num ellipsis">
                      {{ lib.root_path }}
                    </q-item-label>
                  </q-item-section>
                  <q-item-section v-if="lib.id === activeLibId" side>
                    <q-icon name="check" size="15px" color="accent" />
                  </q-item-section>
                </q-item>
              </template>
              <template v-if="companyLibraries.length">
                <q-item-label header class="cc-ws-menu__grp">{{ t('library.space.company') }}</q-item-label>
                <q-item
                  v-for="lib in companyLibraries"
                  :key="lib.id"
                  v-close-popup
                  clickable
                  :active="lib.id === activeLibId"
                  @click="pickLibrary(lib)"
                >
                  <q-item-section avatar><q-icon name="groups" size="16px" /></q-item-section>
                  <q-item-section>
                    <q-item-label>{{ lib.name }}</q-item-label>
                    <q-item-label v-if="lib.root_path" caption class="cc-num ellipsis">
                      {{ lib.root_path }}
                    </q-item-label>
                  </q-item-section>
                  <q-item-section v-if="lib.id === activeLibId" side>
                    <q-icon name="check" size="15px" color="accent" />
                  </q-item-section>
                </q-item>
              </template>
              <q-item v-if="!libraries.length" disable>
                <q-item-section>{{ t('cc.workspace.emptyLibs') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </button>

        <nav v-if="activeLibrary" class="cc-fwb__crumbs" aria-label="breadcrumb">
          <button type="button" class="cc-fwb__crumb" @click="goDir('')">
            {{ t('library.dialog.root') }}
          </button>
          <template v-for="c in crumbs" :key="c.path">
            <q-icon name="chevron_right" size="14px" class="cc-fwb__crumb-sep" aria-hidden="true" />
            <button type="button" class="cc-fwb__crumb" @click="goDir(c.path)">{{ c.name }}</button>
          </template>
        </nav>
      </div>

      <div class="cc-fwb__tools">
        <label class="cc-fwb__search">
          <q-icon name="search" size="15px" aria-hidden="true" />
          <input v-model.trim="filterText" type="search" :placeholder="t('cc.files.searchPlaceholder')" />
        </label>
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="refresh"
          :loading="treeLoading"
          :aria-label="t('common.refresh')"
          @click="refreshWorkspace"
        >
          <q-tooltip>{{ t('common.refresh') }}</q-tooltip>
        </q-btn>
        <q-btn
          v-if="activeLibrary"
          flat
          dense
          round
          size="sm"
          icon="open_in_new"
          :aria-label="t('cc.files.openInLibrary')"
          @click="openInLibraryPage"
        >
          <q-tooltip>{{ t('cc.files.openInLibrary') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          size="sm"
          :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
          :aria-label="t(fullscreen ? 'cc.files.exitFullscreen' : 'cc.files.fullscreen')"
          @click="toggleFullscreen"
        >
          <q-tooltip>{{ t(fullscreen ? 'cc.files.exitFullscreen' : 'cc.files.fullscreen') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <!-- 主三栏工作区 -->
    <div class="cc-fwb__body">
      <!-- 左侧：工作目录 / 工作区变更（右上角图标一键切换） -->
      <aside
        class="cc-fwb__left"
        :aria-label="leftMode === 'changes' ? t('cc.files.dirChanged') : t('cc.files.workingDir')"
      >
        <section class="cc-fwb__box cc-fwb__tree">
          <div class="cc-fwb__sect-head cc-fwb__sect-head--static">
            <q-icon :name="leftMode === 'changes' ? 'difference' : 'account_tree'" size="14px" aria-hidden="true" />
            <span>{{ leftMode === 'changes' ? t('cc.files.dirChanged') : t('cc.files.workingDir') }}</span>
            <span v-if="leftMode === 'changes'" class="cc-fwb__badge cc-num">{{ totalChangesCount }}</span>
            <span v-else-if="activeLibrary" class="cc-fwb__badge cc-num">{{ visibleTreeNodes.length }}</span>
            <span
              v-if="leftMode === 'changes' && gitDiff && (gitDiff.additions || gitDiff.deletions)"
              class="cc-fwb__diff-stat cc-num"
            >
              <span v-if="gitDiff.additions" class="cc-fwb__stat-add">+{{ gitDiff.additions }}</span>
              <span v-if="gitDiff.deletions" class="cc-fwb__stat-del">-{{ gitDiff.deletions }}</span>
            </span>
            <button
              type="button"
              class="cc-fwb__mode-btn"
              :class="{ 'cc-fwb__mode-btn--active': leftMode === 'changes' }"
              :aria-pressed="leftMode === 'changes'"
              :aria-label="
                leftMode === 'changes'
                  ? t('cc.files.switchToTree', '切换到工作目录')
                  : t('cc.files.switchToChanges', '切换到工作区变更')
              "
              @click="toggleLeftMode"
            >
              <q-icon :name="leftMode === 'changes' ? 'account_tree' : 'difference'" size="14px" aria-hidden="true" />
              <span v-if="leftMode === 'tree' && totalChangesCount > 0" class="cc-fwb__mode-dot cc-num">
                {{ totalChangesCount }}
              </span>
              <q-tooltip>
                {{
                  leftMode === 'changes'
                    ? t('cc.files.switchToTree', '切换到工作目录')
                    : t('cc.files.switchToChanges', '切换到工作区变更')
                }}
              </q-tooltip>
            </button>
          </div>
          <q-linear-progress
            v-if="leftMode === 'tree' ? treeLoading : diffLoading"
            indeterminate
            size="2px"
            color="accent"
          />

          <!-- 模式 A：工作目录树 -->
          <div v-if="leftMode === 'tree'" ref="treeListEl" class="cc-fwb__list cc-fwb__list--scroll">
            <template v-if="!activeLibrary">
              <p class="cc-fwb__empty">{{ t('cc.workspace.pickHint') }}</p>
            </template>
            <template v-else-if="treeError">
              <p class="cc-fwb__empty cc-fwb__empty--err">{{ treeError }}</p>
            </template>
            <template v-else>
              <button v-if="currentDir" type="button" class="cc-fwb__item cc-fwb__item--up" @click="goDir(parentDir)">
                <q-icon name="arrow_upward" size="14px" aria-hidden="true" />
                <span class="cc-fwb__iname">{{ t('library.list.up') }}</span>
              </button>
              <div
                v-for="node in visibleTreeNodes"
                :key="node.kind + node.path + node.doc_id"
                :data-node-path="node.path"
                class="cc-fwb__item"
                :class="{
                  'cc-fwb__item--on': node.kind === 'file' && isSelectedLibraryNode(node),
                  'cc-fwb__item--located': node.kind === 'file' && locatedPath === node.path,
                  'cc-fwb__item--dir': node.kind === 'dir',
                }"
                role="button"
                tabindex="0"
                @click="onTreeNodeClick(node)"
                @keydown.enter.prevent="onTreeNodeClick(node)"
              >
                <q-icon
                  v-if="node.kind === 'dir'"
                  name="folder"
                  size="15px"
                  class="cc-fwb__folder-ic"
                  aria-hidden="true"
                />
                <span v-else class="cc-fwb__ext" :class="`cc-fwb__ext--${fileKind(node.name)}`">
                  {{ KIND_LABEL[fileKind(node.name)] }}
                </span>
                <span class="cc-fwb__iname ellipsis" :title="node.name">{{ node.name }}</span>
                <span v-if="node.kind === 'file' && node.size_bytes" class="cc-fwb__imeta cc-num">
                  {{ fmtSize(node.size_bytes) }}
                </span>
                <q-btn
                  v-if="node.kind === 'file'"
                  flat
                  dense
                  round
                  size="xs"
                  icon="chat_bubble_outline"
                  class="cc-fwb__iact"
                  :aria-label="t('cc.files.sendToChat')"
                  @click.stop="sendLibraryNodeToChat(node)"
                >
                  <q-tooltip>{{ t('cc.files.sendToChat') }}</q-tooltip>
                </q-btn>
              </div>
              <p v-if="!visibleTreeNodes.length && !treeLoading" class="cc-fwb__empty">
                {{ t('cc.files.emptyDir') }}
              </p>
            </template>
          </div>

          <!-- 模式 B：工作区变更（Git 变更列表，点击中栏打开行级 Diff 对比） -->
          <div v-else class="cc-fwb__list cc-fwb__list--scroll">
            <div v-if="diffLoading" class="cc-fwb__state">
              <q-spinner-dots size="18px" color="accent" />
            </div>
            <template v-else-if="filteredGitFiles.length">
              <div
                v-for="gf in filteredGitFiles"
                :key="`git:${gf.path}`"
                class="cc-fwb__item cc-fwb__item--git"
                :class="{ 'cc-fwb__item--on': isSelectedDiffFile(gf.path) }"
                role="button"
                tabindex="0"
                @click="selectDiffFile(gf)"
                @keydown.enter.prevent="selectDiffFile(gf)"
              >
                <span class="cc-fwb__git-st" :class="`cc-fwb__git-st--${gitStatusTone(gf.status)}`">
                  {{ gitStatusLetter(gf.status) }}
                </span>
                <span class="cc-fwb__git-info">
                  <span class="cc-fwb__iname ellipsis" :title="gf.path">{{ baseNameOf(gf.path) }}</span>
                  <span v-if="dirOfPath(gf.path)" class="cc-fwb__git-dir ellipsis">{{ dirOfPath(gf.path) }}</span>
                </span>
                <span v-if="gf.additions || gf.deletions" class="cc-fwb__diff-stat cc-num">
                  <span v-if="gf.additions" class="cc-fwb__stat-add">+{{ gf.additions }}</span>
                  <span v-if="gf.deletions" class="cc-fwb__stat-del">-{{ gf.deletions }}</span>
                </span>
              </div>
            </template>
            <template v-else-if="!matchedFleetWorkspace && modifiedWorkspaceNodes.length">
              <div
                v-for="node in modifiedWorkspaceNodes"
                :key="`mod:${node.doc_id}:${node.path}`"
                class="cc-fwb__item cc-fwb__item--git"
                :class="{ 'cc-fwb__item--on': isSelectedLibraryNode(node) }"
                role="button"
                tabindex="0"
                @click="selectLibraryNode(node)"
                @keydown.enter.prevent="selectLibraryNode(node)"
              >
                <span class="cc-fwb__git-st cc-fwb__git-st--mod">M</span>
                <span class="cc-fwb__git-info">
                  <span class="cc-fwb__iname ellipsis" :title="node.path">{{ node.name }}</span>
                  <span v-if="dirOfPath(node.path)" class="cc-fwb__git-dir ellipsis">{{ dirOfPath(node.path) }}</span>
                </span>
              </div>
            </template>
            <p v-else class="cc-fwb__empty">
              {{ t('cc.files.noChangesShort', '当前工作区暂无变更') }}
            </p>
          </div>
        </section>
      </aside>

      <!-- 左拖动分隔条 -->
      <div
        class="cc-fwb__split"
        role="separator"
        aria-orientation="vertical"
        :aria-label="t('cc.files.resizeLeft')"
        :aria-valuenow="leftW"
        :aria-valuemin="SIDE_MIN"
        :aria-valuemax="SIDE_MAX"
        tabindex="0"
        @pointerdown="startSplit('left', $event)"
        @dblclick="resetSplit('left')"
        @keydown="onSplitKey('left', $event)"
      >
        <span class="cc-fwb__split-line" aria-hidden="true" />
      </div>

      <!-- 中间大区域：文档内容预览与编辑 -->
      <main class="cc-fwb__center" :aria-label="t('cc.files.previewArea')">
        <template v-if="selection?.kind === 'library'">
          <div class="cc-fwb__ctx">
            <span class="cc-fwb__ctx-tag">{{ t('cc.files.workingDir') }}</span>
            <span class="cc-fwb__ctx-path cc-num ellipsis" :title="selection.node.path">
              {{ activeLibrary?.name }} / {{ selection.node.path }}
            </span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="chat_bubble_outline"
              class="cc-fwb__ctx-btn"
              :label="t('cc.files.sendToChat')"
              @click="sendLibraryNodeToChat(selection.node)"
            />
          </div>
          <div class="cc-fwb__preview-host">
            <LibraryPreview
              :node="selection.node"
              :library="activeLibrary"
              :local-enabled="localEnabled"
              :favorite="false"
              @saved="refreshWorkspace"
            />
          </div>
        </template>

        <template v-else-if="selection?.kind === 'artifact'">
          <div class="cc-fwb__ctx">
            <span class="cc-fwb__ctx-tag" :class="`cc-fwb__ctx-tag--${selection.role}`">
              {{ selection.role === 'input' ? t('cc.files.gaveToAi') : t('cc.files.aiOutput') }}
            </span>
            <span class="cc-fwb__ctx-path ellipsis" :title="selection.artifact.name">
              {{ selection.artifact.name }}
            </span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="chat_bubble_outline"
              class="cc-fwb__ctx-btn"
              :label="t('cc.files.sendToChat')"
              @click="sendArtifactToChat(selection.artifact)"
            />
          </div>
          <div class="cc-fwb__preview-host cc-fwb__preview-host--pad">
            <ArtifactPreview
              :artifact-id="selection.artifact.id"
              show-download
              @download="downloadArtifact(selection.artifact.id)"
            />
          </div>
        </template>

        <template v-else-if="selection?.kind === 'diff'">
          <div class="cc-fwb__ctx">
            <span class="cc-fwb__git-st" :class="`cc-fwb__git-st--${gitStatusTone(selection.file.status)}`">
              {{ gitStatusLetter(selection.file.status) }}
            </span>
            <span class="cc-fwb__ctx-path cc-num ellipsis" :title="selection.file.path">
              {{ selection.file.path }}
            </span>
            <span class="cc-fwb__diff-stat cc-num">
              <span v-if="selection.file.additions" class="cc-fwb__stat-add">+{{ selection.file.additions }}</span>
              <span v-if="selection.file.deletions" class="cc-fwb__stat-del">-{{ selection.file.deletions }}</span>
            </span>
            <q-btn
              v-if="selection.libraryNode"
              flat
              dense
              no-caps
              size="sm"
              :icon="diffViewMode === 'diff' ? 'description' : 'difference'"
              class="cc-fwb__ctx-btn"
              :label="
                diffViewMode === 'diff' ? t('cc.files.viewFullFile', '查看全文') : t('cc.files.viewDiff', '变更对比')
              "
              @click="diffViewMode = diffViewMode === 'diff' ? 'file' : 'diff'"
            />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="chat_bubble_outline"
              class="cc-fwb__ctx-btn"
              :label="t('cc.files.sendToChat')"
              @click="sendDiffFileToChat(selection.file)"
            />
          </div>
          <div v-if="diffViewMode === 'file' && selection.libraryNode" class="cc-fwb__preview-host">
            <LibraryPreview
              :node="selection.libraryNode"
              :library="activeLibrary"
              :local-enabled="localEnabled"
              :favorite="false"
              @saved="refreshWorkspace"
            />
          </div>
          <div v-else class="cc-fwb__diff-host">
            <p v-if="selection.file.binary" class="cc-fwb__empty">
              {{ t('cc.files.binaryDiffHint', '二进制文件，点击上方「查看全文」预览内容') }}
            </p>
            <p v-else-if="!selection.file.hunks.length" class="cc-fwb__empty">
              {{ t('cc.files.emptyDiffHint', '暂无文本差异（可能为重命名或空变更）') }}
            </p>
            <div v-else class="cc-fwb__diff-code">
              <template v-for="(hunk, hi) in selection.file.hunks" :key="hi">
                <div class="cc-fwb__diff-hunk cc-num">{{ hunk.header }}</div>
                <div
                  v-for="(line, li) in hunk.lines"
                  :key="`${hi}-${li}`"
                  class="cc-fwb__diff-line"
                  :class="`cc-fwb__diff-line--${line.kind}`"
                >
                  <span class="cc-fwb__diff-ln cc-num">{{ line.oldNo || '' }}</span>
                  <span class="cc-fwb__diff-ln cc-num">{{ line.newNo || '' }}</span>
                  <span class="cc-fwb__diff-sign cc-num">{{
                    line.kind === 'add' ? '+' : line.kind === 'del' ? '-' : ' '
                  }}</span>
                  <span class="cc-fwb__diff-txt">{{ line.text }}</span>
                </div>
              </template>
              <p v-if="selection.file.truncated" class="cc-fwb__empty">
                {{ t('cc.files.diffTruncated', '变更内容较长，已截断展示') }}
              </p>
            </div>
          </div>
        </template>

        <div v-else class="cc-fwb__placeholder">
          <q-icon name="description" size="36px" class="cc-fwb__placeholder-ic" aria-hidden="true" />
          <p class="cc-fwb__placeholder-title">{{ t('cc.files.selectToPreview') }}</p>
          <p class="cc-fwb__placeholder-desc">{{ t('cc.files.selectToPreviewDesc') }}</p>
        </div>
      </main>

      <!-- 右拖动分隔条 -->
      <div
        class="cc-fwb__split"
        role="separator"
        aria-orientation="vertical"
        :aria-label="t('cc.files.resizeRight')"
        :aria-valuenow="rightW"
        :aria-valuemin="SIDE_MIN"
        :aria-valuemax="SIDE_MAX"
        tabindex="0"
        @pointerdown="startSplit('right', $event)"
        @dblclick="resetSplit('right')"
        @keydown="onSplitKey('right', $event)"
      >
        <span class="cc-fwb__split-line" aria-hidden="true" />
      </div>

      <!-- 右侧：上方「交给 AI 的文档」 + 下方「AI 产出文档」 -->
      <aside class="cc-fwb__right" :aria-label="t('cc.files.aiOutputsAndChanges')">
        <!-- 右侧上方：交给 AI 的文档 -->
        <section class="cc-fwb__box cc-fwb__inputs">
          <button
            type="button"
            class="cc-fwb__sect-head"
            :aria-expanded="!inputsCollapsed"
            @click="inputsCollapsed = !inputsCollapsed"
          >
            <q-icon name="upload_file" size="14px" aria-hidden="true" />
            <span>{{ t('cc.files.gaveToAi') }}</span>
            <span class="cc-fwb__badge cc-num">{{ filteredInputs.length }}</span>
            <q-icon
              name="expand_more"
              size="15px"
              class="cc-fwb__chev"
              :class="{ 'cc-fwb__chev--open': !inputsCollapsed }"
              aria-hidden="true"
            />
          </button>
          <div v-show="!inputsCollapsed" class="cc-fwb__list">
            <div
              v-for="a in filteredInputs"
              :key="a.id"
              class="cc-fwb__item"
              :class="{ 'cc-fwb__item--on': isSelectedArtifact(a.id) }"
              role="button"
              tabindex="0"
              @click="selectArtifact(a, 'input')"
              @keydown.enter.prevent="selectArtifact(a, 'input')"
            >
              <span class="cc-fwb__ext" :class="`cc-fwb__ext--${fileKind(a.name)}`">{{ fileExt(a.name) }}</span>
              <span class="cc-fwb__iname ellipsis" :title="a.name">{{ a.name }}</span>
              <span class="cc-fwb__imeta cc-num">{{ fmtSize(a.size) }}</span>
              <q-btn
                flat
                dense
                round
                size="xs"
                icon="download"
                class="cc-fwb__iact"
                :aria-label="t('cc.files.download')"
                @click.stop="downloadArtifact(a.id)"
              >
                <q-tooltip>{{ t('cc.files.download') }}</q-tooltip>
              </q-btn>
            </div>
            <p v-if="!filteredInputs.length && !loading" class="cc-fwb__empty">
              {{ t('cc.files.noInputsShort') }}
            </p>
          </div>
        </section>

        <!-- 右侧下方：AI 产出文档（平铺纯文件行，执行者作为右侧轻量来源徽章，不再混淆为产物项） -->
        <section class="cc-fwb__box cc-fwb__ai-out">
          <button
            type="button"
            class="cc-fwb__sect-head"
            :aria-expanded="!outputsCollapsed"
            @click="outputsCollapsed = !outputsCollapsed"
          >
            <q-icon name="auto_awesome" size="14px" aria-hidden="true" />
            <span>{{ t('cc.files.aiOutput') }}</span>
            <span class="cc-fwb__badge cc-num">{{ flatOutputFiles.length }}</span>
            <q-icon
              name="expand_more"
              size="15px"
              class="cc-fwb__chev"
              :class="{ 'cc-fwb__chev--open': !outputsCollapsed }"
              aria-hidden="true"
            />
          </button>
          <div v-show="!outputsCollapsed" class="cc-fwb__list cc-fwb__list--scroll">
            <div
              v-for="item in flatOutputFiles"
              :key="item.artifact.id"
              class="cc-fwb__item"
              :class="{ 'cc-fwb__item--on': isSelectedArtifact(item.artifact.id) }"
              role="button"
              tabindex="0"
              @click="selectArtifact(item.artifact, 'output')"
              @keydown.enter.prevent="selectArtifact(item.artifact, 'output')"
            >
              <span class="cc-fwb__ext" :class="`cc-fwb__ext--${fileKind(item.artifact.name)}`">{{
                fileExt(item.artifact.name)
              }}</span>
              <span class="cc-fwb__iname ellipsis" :title="item.artifact.name">{{ item.artifact.name }}</span>
              <span
                class="cc-fwb__producer ellipsis"
                :title="t('cc.files.producedBy', { who: item.producer }, `由 ${item.producer} 产出`)"
              >
                {{ item.producer }}
              </span>
              <q-btn
                flat
                dense
                round
                size="xs"
                icon="download"
                class="cc-fwb__iact"
                :aria-label="t('cc.files.download')"
                @click.stop="downloadArtifact(item.artifact.id)"
              >
                <q-tooltip>{{ t('cc.files.download') }}</q-tooltip>
              </q-btn>
            </div>
            <p v-if="!flatOutputFiles.length && !loading" class="cc-fwb__empty">
              {{ t('cc.files.noOutputsShort') }}
            </p>
            <p v-if="failed" class="cc-fwb__empty cc-fwb__empty--err" role="status">
              {{ t('cc.files.partial') }}
            </p>
          </div>
        </section>
      </aside>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { Notify } from 'quasar';
import ArtifactPreview from '../../artifact/ArtifactPreview.vue';
import LibraryPreview from '../../library/components/LibraryPreview.vue';
import type { ArtifactMeta } from '../../artifact/types';
import type { KnowledgeCollection, KnowledgeDocument, VaultTreeNode } from '../../knowledge/types';
import { listDocuments, listVaultTree } from '../../knowledge/api';
import { fileKind, isLocalLibrary, KIND_LABEL, localPathOf, spaceOf } from '../../library/model';
import { getDiff, type DiffFile, type DiffResult, type Workspace } from '../../fleet/api';
import { useArtifactStore } from '../../../stores/artifact';
import { fileExt, fmtSize } from '../handoff';
import { flat, taskStart, type ConvTask } from '../model';
import type { ExecOutputs } from '../useTaskFiles';

const props = defineProps<{
  task: ConvTask;
  inputs: ArtifactMeta[];
  outputs: ExecOutputs[];
  loading: boolean;
  failed: boolean;
  libraries?: KnowledgeCollection[];
  workspaces?: Workspace[];
  workspaceLibId?: string;
  workspaceDir?: string;
}>();

const emit = defineEmits<{
  'select-workspace': [payload: { libId: string; dir: string; name: string }];
  'send-to-chat': [payload: { name: string; path: string; source: 'library' | 'artifact' }];
  refresh: [];
}>();

const { t } = useI18n();
const router = useRouter();
const artifactStore = useArtifactStore();

// ——— 全屏显示 ———
const fullscreen = ref(false);
function toggleFullscreen() {
  fullscreen.value = !fullscreen.value;
}
function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && fullscreen.value) {
    event.preventDefault();
    fullscreen.value = false;
  }
}

// ——— 左右栏可拖动调宽（持久到 localStorage） ———
const LEFT_KEY = 'cc.files.leftW';
const RIGHT_KEY = 'cc.files.rightW';
const SIDE_MIN = 190;
const SIDE_MAX = 460;
const SIDE_DEFAULT = 264;

function readWidth(key: string): number {
  try {
    const raw = window.localStorage.getItem(key);
    const n = raw ? Number(raw) : Number.NaN;
    return Number.isFinite(n) ? Math.min(SIDE_MAX, Math.max(SIDE_MIN, Math.round(n))) : SIDE_DEFAULT;
  } catch {
    return SIDE_DEFAULT;
  }
}
function saveWidth(key: string, val: number) {
  try {
    window.localStorage.setItem(key, String(Math.round(val)));
  } catch {
    /* ignore storage errors */
  }
}

const rootEl = ref<HTMLElement | null>(null);
const treeListEl = ref<HTMLElement | null>(null);
const leftMode = ref<'tree' | 'changes'>('tree');
function toggleLeftMode() {
  const next = leftMode.value === 'tree' ? 'changes' : 'tree';
  leftMode.value = next;
  if (next === 'tree') {
    const sel = selection.value;
    const targetPath =
      sel?.kind === 'diff' ? sel.libraryNode?.path || sel.file.path : sel?.kind === 'library' ? sel.node.path : '';
    if (targetPath) void locatePathInLeftTree(targetPath);
  }
}
const leftW = ref(readWidth(LEFT_KEY));
const rightW = ref(readWidth(RIGHT_KEY));
const resizingSide = ref<'left' | 'right' | null>(null);
let dragStartX = 0;
let dragStartW = 0;

const gridStyle = computed(() => ({
  '--cc-fwb-left': `${leftW.value}px`,
  '--cc-fwb-right': `${rightW.value}px`,
}));

function startSplit(side: 'left' | 'right', event: PointerEvent) {
  if (event.button !== 0) return;
  event.preventDefault();
  resizingSide.value = side;
  dragStartX = event.clientX;
  dragStartW = side === 'left' ? leftW.value : rightW.value;
  window.addEventListener('pointermove', onSplitMove);
  window.addEventListener('pointerup', onSplitUp);
  window.addEventListener('pointercancel', onSplitUp);
}

function onSplitMove(event: PointerEvent) {
  if (!resizingSide.value) return;
  const delta = event.clientX - dragStartX;
  const raw = resizingSide.value === 'left' ? dragStartW + delta : dragStartW - delta;
  const clamped = Math.min(SIDE_MAX, Math.max(SIDE_MIN, Math.round(raw)));
  if (resizingSide.value === 'left') leftW.value = clamped;
  else rightW.value = clamped;
}

function onSplitUp() {
  if (!resizingSide.value) return;
  saveWidth(
    resizingSide.value === 'left' ? LEFT_KEY : RIGHT_KEY,
    resizingSide.value === 'left' ? leftW.value : rightW.value,
  );
  resizingSide.value = null;
  window.removeEventListener('pointermove', onSplitMove);
  window.removeEventListener('pointerup', onSplitUp);
  window.removeEventListener('pointercancel', onSplitUp);
}

function resetSplit(side: 'left' | 'right') {
  if (side === 'left') {
    leftW.value = SIDE_DEFAULT;
    saveWidth(LEFT_KEY, SIDE_DEFAULT);
  } else {
    rightW.value = SIDE_DEFAULT;
    saveWidth(RIGHT_KEY, SIDE_DEFAULT);
  }
}

function onSplitKey(side: 'left' | 'right', event: KeyboardEvent) {
  const step = 18;
  const cur = side === 'left' ? leftW.value : rightW.value;
  if (event.key === 'ArrowLeft') {
    event.preventDefault();
    const next = Math.min(SIDE_MAX, Math.max(SIDE_MIN, side === 'left' ? cur - step : cur + step));
    if (side === 'left') leftW.value = next;
    else rightW.value = next;
    saveWidth(side === 'left' ? LEFT_KEY : RIGHT_KEY, next);
  } else if (event.key === 'ArrowRight') {
    event.preventDefault();
    const next = Math.min(SIDE_MAX, Math.max(SIDE_MIN, side === 'left' ? cur + step : cur - step));
    if (side === 'left') leftW.value = next;
    else rightW.value = next;
    saveWidth(side === 'left' ? LEFT_KEY : RIGHT_KEY, next);
  } else if (event.key === 'Home') {
    event.preventDefault();
    resetSplit(side);
  }
}

// ——— 工作空间 & 工作目录树（与工作台 › 资料同源） ———
const libraries = computed(() => props.libraries ?? []);
const mineLibraries = computed(() => libraries.value.filter((c) => spaceOf(c) === 'mine'));
const companyLibraries = computed(() => libraries.value.filter((c) => spaceOf(c) === 'company'));

const activeLibId = computed(() => {
  if (props.workspaceLibId && libraries.value.some((c) => c.id === props.workspaceLibId)) {
    return props.workspaceLibId;
  }
  const firstLocal = libraries.value.find((c) => isLocalLibrary(c));
  return firstLocal?.id ?? libraries.value[0]?.id ?? '';
});

const activeLibrary = computed(() => libraries.value.find((c) => c.id === activeLibId.value) ?? null);
const localEnabled = computed(() => Boolean(activeLibrary.value && isLocalLibrary(activeLibrary.value)));

const currentDir = ref(props.workspaceDir ?? '');
watch(
  () => [props.workspaceLibId, props.workspaceDir],
  ([, dir]) => {
    currentDir.value = dir ?? '';
  },
);

function dirOfPath(relPath: string): string {
  const parts = relPath.replace(/\\/g, '/').split('/').filter(Boolean);
  parts.pop();
  return parts.join('/');
}

function baseNameOf(relPath: string): string {
  const parts = relPath.replace(/\\/g, '/').split('/').filter(Boolean);
  return parts[parts.length - 1] ?? relPath;
}

const parentDir = computed(() => dirOfPath(currentDir.value));
const crumbs = computed(() => {
  const parts = currentDir.value.split('/').filter(Boolean);
  return parts.map((name, idx) => ({
    name,
    path: parts.slice(0, idx + 1).join('/'),
  }));
});

const filterText = ref('');
const inputsCollapsed = ref(false);
const outputsCollapsed = ref(false);
const treeNodes = ref<VaultTreeNode[]>([]);
const allLibDocs = ref<KnowledgeDocument[]>([]);
const treeLoading = ref(false);
const treeError = ref('');
const locatedPath = ref('');
const gitDiff = ref<DiffResult | null>(null);
const diffLoading = ref(false);
const diffViewMode = ref<'diff' | 'file'>('diff');
let locateTimer: ReturnType<typeof setTimeout> | null = null;
let treeSeq = 0;
let docsSeq = 0;
let diffSeq = 0;

function normalizeFsPath(p?: string): string {
  return (p ?? '').replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase();
}

const matchedFleetWorkspace = computed<Workspace | null>(() => {
  const wsList = props.workspaces ?? [];
  if (!wsList.length) return null;
  const lib = activeLibrary.value;
  if (lib) {
    const libRoot = normalizeFsPath(lib.root_path);
    if (libRoot) {
      const byPath = wsList.find((w) => {
        const wp = normalizeFsPath(w.path);
        return wp === libRoot || wp.startsWith(`${libRoot}/`) || libRoot.startsWith(`${wp}/`);
      });
      if (byPath) return byPath;
    }
    const libName = lib.name.trim().toLowerCase();
    const byName = wsList.find((w) => w.name.trim().toLowerCase() === libName);
    if (byName) return byName;
  }
  return null;
});

async function loadGitDiff() {
  const ws = matchedFleetWorkspace.value;
  const seq = ++diffSeq;
  if (!ws) {
    gitDiff.value = null;
    diffLoading.value = false;
    return;
  }
  diffLoading.value = true;
  try {
    const res = await getDiff(ws.id, '', { silent: true });
    if (seq === diffSeq) gitDiff.value = res;
  } catch {
    if (seq === diffSeq) gitDiff.value = null;
  } finally {
    if (seq === diffSeq) diffLoading.value = false;
  }
}

async function loadTree() {
  const libId = activeLibId.value;
  const seq = ++treeSeq;
  if (!libId) {
    treeNodes.value = [];
    treeError.value = '';
    return;
  }
  treeLoading.value = true;
  treeError.value = '';
  try {
    const rows = await listVaultTree(libId, currentDir.value);
    if (seq !== treeSeq) return;
    treeNodes.value = [...rows].sort((a, b) => {
      if (a.kind !== b.kind) return a.kind === 'dir' ? -1 : 1;
      return a.name.localeCompare(b.name);
    });
  } catch {
    if (seq === treeSeq) treeError.value = t('cc.files.treeLoadFailed');
  } finally {
    if (seq === treeSeq) treeLoading.value = false;
  }
}

async function loadAllDocs() {
  const libId = activeLibId.value;
  const seq = ++docsSeq;
  if (!libId) {
    allLibDocs.value = [];
    return;
  }
  try {
    const res = await listDocuments(libId, { limit: 200 });
    if (seq === docsSeq) allLibDocs.value = res.items;
  } catch {
    if (seq === docsSeq) allLibDocs.value = [];
  }
}

function refreshWorkspace() {
  void loadTree();
  void loadAllDocs();
  void loadGitDiff();
  emit('refresh');
}

watch([activeLibId, currentDir], () => void loadTree(), { immediate: true });
watch(activeLibId, () => void loadAllDocs(), { immediate: true });
watch(
  () => matchedFleetWorkspace.value?.id ?? '',
  () => void loadGitDiff(),
  { immediate: true },
);

function pickLibrary(lib: KnowledgeCollection) {
  currentDir.value = '';
  emit('select-workspace', { libId: lib.id, dir: '', name: lib.name });
}

function goDir(dir: string) {
  currentDir.value = dir;
  if (activeLibrary.value) {
    emit('select-workspace', { libId: activeLibrary.value.id, dir, name: activeLibrary.value.name });
  }
}

function openInLibraryPage() {
  if (!activeLibrary.value) return;
  void router.push({
    path: '/knowledge',
    query: { lib: activeLibrary.value.id, ...(currentDir.value ? { dir: currentDir.value } : {}) },
  });
}

// ——— 搜索过滤 ———
const needle = computed(() => filterText.value.trim().toLowerCase());

const filteredInputs = computed(() => {
  if (!needle.value) return props.inputs;
  return props.inputs.filter((a) => a.name.toLowerCase().includes(needle.value));
});

const visibleTreeNodes = computed(() => {
  if (!needle.value) return treeNodes.value;
  return treeNodes.value.filter((n) => n.name.toLowerCase().includes(needle.value));
});

const flatOutputFiles = computed(() => {
  const rows: Array<{ artifact: ArtifactMeta; producer: string }> = [];
  for (const exec of flat(props.task)) {
    const files = props.outputs.find((o) => o.exec.id === exec.id)?.files ?? [];
    for (const artifact of files) {
      if (needle.value && !artifact.name.toLowerCase().includes(needle.value)) continue;
      rows.push({ artifact, producer: exec.executorName });
    }
  }
  return rows;
});

const filteredGitFiles = computed<DiffFile[]>(() => {
  const files = gitDiff.value?.files ?? [];
  if (!needle.value) return files;
  return files.filter((f) => f.path.toLowerCase().includes(needle.value));
});

function gitStatusLetter(status: string): string {
  const s = (status || '').trim().toUpperCase();
  if (s.startsWith('A') || s === 'UNTRACKED' || s === '?') return 'A';
  if (s.startsWith('D')) return 'D';
  if (s.startsWith('R')) return 'R';
  return 'M';
}

function gitStatusTone(status: string): 'add' | 'del' | 'ren' | 'mod' {
  const l = gitStatusLetter(status);
  if (l === 'A') return 'add';
  if (l === 'D') return 'del';
  if (l === 'R') return 'ren';
  return 'mod';
}

const taskStartMs = computed(() => {
  const iso = taskStart(props.task);
  const ms = iso ? Date.parse(iso) : Number.NaN;
  return Number.isFinite(ms) ? ms : Number.NaN;
});

function docToTreeNode(doc: KnowledgeDocument): VaultTreeNode {
  const path = (doc.rel_path || doc.source || '').replace(/\\/g, '/');
  return {
    name: baseNameOf(path),
    path,
    kind: 'file',
    doc_id: doc.id,
    summary: doc.summary ?? '',
    tags: doc.tags ?? [],
    doc_type: doc.doc_type ?? '',
    status: doc.status ?? 'indexed',
    size_bytes: doc.size_bytes ?? 0,
    updated_at: doc.updated_at || doc.created_at || '',
    error_message: doc.error_message ?? '',
  };
}

const modifiedWorkspaceNodes = computed<VaultTreeNode[]>(() => {
  if (!Number.isFinite(taskStartMs.value)) return [];
  const seen = new Map<string, VaultTreeNode>();
  for (const doc of allLibDocs.value) {
    const updated = doc.updated_at || doc.created_at;
    if (!updated) continue;
    const ms = Date.parse(updated);
    if (!Number.isFinite(ms) || ms < taskStartMs.value - 60_000) continue;
    const node = docToTreeNode(doc);
    if (needle.value && !node.name.toLowerCase().includes(needle.value)) continue;
    seen.set(node.path || node.doc_id, node);
  }
  for (const n of treeNodes.value) {
    if (n.kind !== 'file' || !n.updated_at) continue;
    const ms = Date.parse(n.updated_at);
    if (!Number.isFinite(ms) || ms < taskStartMs.value - 60_000) continue;
    if (needle.value && !n.name.toLowerCase().includes(needle.value)) continue;
    if (!seen.has(n.path || n.doc_id)) seen.set(n.path || n.doc_id, n);
  }
  return [...seen.values()].sort((a, b) => (b.updated_at || '').localeCompare(a.updated_at || ''));
});

const totalChangesCount = computed(() =>
  matchedFleetWorkspace.value ? filteredGitFiles.value.length : modifiedWorkspaceNodes.value.length,
);

// ——— 中间区域选中预览 + 左侧工作目录自动定位联动 ———
type Selection =
  | { kind: 'library'; node: VaultTreeNode }
  | { kind: 'artifact'; artifact: ArtifactMeta; role: 'input' | 'output' }
  | { kind: 'diff'; file: DiffFile; libraryNode: VaultTreeNode | null };

const selection = ref<Selection | null>(null);

const isSelectedDiffFile = (path: string) =>
  Boolean(selection.value?.kind === 'diff' && selection.value.file.path === path);

const isSelectedLibraryNode = (node: VaultTreeNode) =>
  Boolean(
    selection.value?.kind === 'library' &&
    (selection.value.node.doc_id
      ? selection.value.node.doc_id === node.doc_id
      : selection.value.node.path === node.path),
  );

const isSelectedArtifact = (id: string) =>
  Boolean(selection.value?.kind === 'artifact' && selection.value.artifact.id === id);

async function locatePathInLeftTree(relPath: string) {
  const clean = relPath.replace(/\\/g, '/').replace(/^\/+/, '');
  if (!clean) return;
  const targetDir = dirOfPath(clean);
  if (currentDir.value !== targetDir) {
    currentDir.value = targetDir;
    await loadTree();
  }
  locatedPath.value = clean;
  if (locateTimer) clearTimeout(locateTimer);
  locateTimer = setTimeout(() => {
    locatedPath.value = '';
    locateTimer = null;
  }, 2400);
  await nextTick();
  const container = treeListEl.value;
  if (!container) return;
  const escaped = typeof CSS !== 'undefined' && typeof CSS.escape === 'function' ? CSS.escape(clean) : clean;
  const targetEl = container.querySelector<HTMLElement>(`[data-node-path="${escaped}"]`);
  targetEl?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
}

function selectLibraryNode(node: VaultTreeNode) {
  // 若本地新落盘文件尚未完成后台知识库索引（doc_id 为空），优先匹配同名会话产物直接预览
  if (!node.doc_id) {
    const lower = node.name.trim().toLowerCase();
    const matchedOut = flatOutputFiles.value.find((item) => item.artifact.name.trim().toLowerCase() === lower);
    if (matchedOut) {
      selection.value = { kind: 'artifact', artifact: matchedOut.artifact, role: 'output' };
      return;
    }
    const matchedIn = props.inputs.find((a) => a.name.trim().toLowerCase() === lower);
    if (matchedIn) {
      selection.value = { kind: 'artifact', artifact: matchedIn, role: 'input' };
      return;
    }
  }
  selection.value = { kind: 'library', node };
}

async function selectDiffFile(file: DiffFile) {
  diffViewMode.value = 'diff';
  const clean = file.path.replace(/\\/g, '/').replace(/^\/+/, '');
  const ws = matchedFleetWorkspace.value;
  const lib = activeLibrary.value;
  // 若 fleet workspace 是资料库根路径的子目录，拼出相对于资料库的路径供全文预览
  let libRel = clean;
  if (ws && lib?.root_path) {
    const wsNorm = normalizeFsPath(ws.path);
    const libNorm = normalizeFsPath(lib.root_path);
    if (wsNorm.startsWith(`${libNorm}/`)) {
      const prefix = ws.path
        .replace(/\\/g, '/')
        .slice(lib.root_path.replace(/\\/g, '/').replace(/\/+$/, '').length + 1);
      libRel = prefix ? `${prefix}/${clean}` : clean;
    }
  }
  const hitDoc = allLibDocs.value.find((d) => {
    const p = (d.rel_path || d.source || '').replace(/\\/g, '/').replace(/^\/+/, '');
    return p.toLowerCase() === libRel.toLowerCase() || p.toLowerCase() === clean.toLowerCase();
  });
  const libraryNode = hitDoc ? docToTreeNode(hitDoc) : null;
  selection.value = { kind: 'diff', file, libraryNode };
  if (leftMode.value === 'tree') {
    await locatePathInLeftTree(libraryNode?.path || libRel);
  }
}

function sendDiffFileToChat(file: DiffFile) {
  const ws = matchedFleetWorkspace.value;
  const resolved = ws?.path ? localPathOf(ws.path, file.path) : file.path;
  emit('send-to-chat', { name: baseNameOf(file.path), path: resolved, source: 'library' });
}

function selectArtifact(artifact: ArtifactMeta, role: 'input' | 'output') {
  selection.value = { kind: 'artifact', artifact, role };
  // 若工作目录中存在同名文档，自动切回工作目录并在左侧定位到该文件位置
  const lower = artifact.name.trim().toLowerCase();
  if (!lower) return;
  const hitDoc = allLibDocs.value.find((d) => baseNameOf(d.rel_path || d.source || '').toLowerCase() === lower);
  if (hitDoc?.rel_path) {
    leftMode.value = 'tree';
    void locatePathInLeftTree(hitDoc.rel_path);
    return;
  }
  const hitNode = treeNodes.value.find((n) => n.kind === 'file' && n.name.toLowerCase() === lower);
  if (hitNode?.path) {
    leftMode.value = 'tree';
    void locatePathInLeftTree(hitNode.path);
  }
}

function onTreeNodeClick(node: VaultTreeNode) {
  if (node.kind === 'dir') goDir(node.path);
  else selectLibraryNode(node);
}

watch(
  () => props.task.id,
  () => {
    selection.value = null;
  },
);

function sendLibraryNodeToChat(node: VaultTreeNode) {
  const lib = activeLibrary.value;
  const resolvedPath =
    lib && isLocalLibrary(lib) ? localPathOf(lib.root_path, node.path) : `${lib?.name ?? ''}/${node.path}`;
  emit('send-to-chat', { name: node.name, path: resolvedPath, source: 'library' });
}

function sendArtifactToChat(artifact: ArtifactMeta) {
  emit('send-to-chat', { name: artifact.name, path: artifact.name, source: 'artifact' });
}

async function downloadArtifact(id: string) {
  try {
    await artifactStore.download({ id });
  } catch {
    Notify.create({ type: 'negative', message: t('uiSystem.operations.downloadFailed') });
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown);
});
onUnmounted(() => {
  if (locateTimer) clearTimeout(locateTimer);
  onSplitUp();
  window.removeEventListener('keydown', onKeydown);
});
</script>
