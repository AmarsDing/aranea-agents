<template>
  <div class="ofc-suite" :class="`ofc-suite--${kind}`" @keydown="onSuiteKeydown">
    <!-- ==================== 顶部 Office 功能区（单行紧凑不换行） ==================== -->
    <div class="ofc-ribbon" role="toolbar" :aria-label="t('library.office.ribbonAria')">
      <!-- 模式与保存组 -->
      <div class="ofc-ribbon__grp">
        <button
          v-if="kind === 'docx'"
          type="button"
          class="ofc-rbtn"
          :class="{ 'ofc-rbtn--on': showOutline }"
          :title="t('library.office.outline')"
          :aria-label="t('library.office.outline')"
          :aria-pressed="showOutline"
          @click="showOutline = !showOutline"
        >
          <q-icon name="toc" size="16px" />
        </button>
        <button
          v-if="!editing"
          type="button"
          class="ofc-rbtn ofc-rbtn--primary"
          :title="t('library.office.enterEdit')"
          @click="startEdit"
        >
          <q-icon name="edit_note" size="16px" />
          <span>{{ t('library.office.enterEdit') }}</span>
        </button>
        <template v-else>
          <button
            type="button"
            class="ofc-rbtn ofc-rbtn--primary"
            :disabled="!dirty || saving"
            :title="t('library.office.saveFile')"
            @click="saveNow"
          >
            <q-icon name="save" size="16px" />
            <span>{{ saving ? t('library.preview.saving') : t('library.preview.save') }}</span>
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :disabled="saving"
            :title="t('library.office.exitEdit')"
            @click="requestStopEdit"
          >
            <q-icon name="close" size="15px" />
            <span>{{ t('library.office.exitEdit') }}</span>
          </button>
        </template>
      </div>

      <!-- ==================== Word 编辑功能组 ==================== -->
      <template v-if="kind === 'docx' && editing">
        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <select
            class="ofc-rsel"
            :aria-label="t('library.office.styleNormal')"
            @change="onWordBlockStyle(($event.target as HTMLSelectElement).value)"
          >
            <option value="P">{{ t('library.office.styleNormal') }}</option>
            <option value="H1">{{ t('library.office.styleH1') }}</option>
            <option value="H2">{{ t('library.office.styleH2') }}</option>
            <option value="H3">{{ t('library.office.styleH3') }}</option>
          </select>
          <select
            class="ofc-rsel ofc-rsel--font"
            :aria-label="t('library.office.fontYahei')"
            @change="onWordFontFamily(($event.target as HTMLSelectElement).value)"
          >
            <option v-for="f in WORD_FONTS" :key="f.value" :value="f.value">{{ t(f.labelKey) }}</option>
          </select>
          <select
            class="ofc-rsel ofc-rsel--sz"
            defaultValue="12"
            @change="onWordFontSize(Number(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="pt in WORD_SIZES" :key="pt" :value="pt">{{ pt }}pt</option>
          </select>
        </div>

        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.bold')"
            @mousedown.prevent
            @click="execWordCmd('bold')"
          >
            <q-icon name="format_bold" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.italic')"
            @mousedown.prevent
            @click="execWordCmd('italic')"
          >
            <q-icon name="format_italic" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.underline')"
            @mousedown.prevent
            @click="execWordCmd('underline')"
          >
            <q-icon name="format_underlined" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.strike')"
            @mousedown.prevent
            @click="execWordCmd('strikeThrough')"
          >
            <q-icon name="strikethrough_s" size="16px" />
          </button>

          <!-- 文字颜色 -->
          <button type="button" class="ofc-rbtn" :title="t('library.office.textColor')" @mousedown.prevent>
            <q-icon name="format_color_text" size="16px" />
            <q-menu anchor="bottom left" self="top left">
              <div class="ofc-palette">
                <button
                  v-for="c in TEXT_COLORS"
                  :key="c"
                  type="button"
                  class="ofc-swatch"
                  :style="{ backgroundColor: c }"
                  @mousedown.prevent
                  @click="execWordCmd('foreColor', c)"
                />
              </div>
            </q-menu>
          </button>

          <!-- 突出显示底色 -->
          <button type="button" class="ofc-rbtn" :title="t('library.office.highlight')" @mousedown.prevent>
            <q-icon name="border_color" size="15px" />
            <q-menu anchor="bottom left" self="top left">
              <div class="ofc-palette">
                <button
                  v-for="c in HIGHLIGHT_COLORS"
                  :key="c"
                  type="button"
                  class="ofc-swatch"
                  :style="{ backgroundColor: c }"
                  @mousedown.prevent
                  @click="execWordCmd('hiliteColor', c)"
                />
              </div>
            </q-menu>
          </button>
        </div>

        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.alignLeft')"
            @mousedown.prevent
            @click="execWordCmd('justifyLeft')"
          >
            <q-icon name="format_align_left" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.alignCenter')"
            @mousedown.prevent
            @click="execWordCmd('justifyCenter')"
          >
            <q-icon name="format_align_center" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.alignRight')"
            @mousedown.prevent
            @click="execWordCmd('justifyRight')"
          >
            <q-icon name="format_align_right" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.alignJustify')"
            @mousedown.prevent
            @click="execWordCmd('justifyFull')"
          >
            <q-icon name="format_align_justify" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.ul')"
            @mousedown.prevent
            @click="execWordCmd('insertUnorderedList')"
          >
            <q-icon name="format_list_bulleted" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.ol')"
            @mousedown.prevent
            @click="execWordCmd('insertOrderedList')"
          >
            <q-icon name="format_list_numbered" size="16px" />
          </button>
        </div>

        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.insertTable')"
            @mousedown.prevent
            @click="insertWordTable"
          >
            <q-icon name="grid_on" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.addRow')"
            @mousedown.prevent
            @click="mutateWordTable('addRow')"
          >
            <q-icon name="table_rows" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.addCol')"
            @mousedown.prevent
            @click="mutateWordTable('addCol')"
          >
            <q-icon name="view_column" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.office.addPage')"
            @mousedown.prevent
            @click="appendWordPage"
          >
            <q-icon name="note_add" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.undo')"
            @mousedown.prevent
            @click="execWordCmd('undo')"
          >
            <q-icon name="undo" size="16px" />
          </button>
          <button
            type="button"
            class="ofc-rbtn"
            :title="t('library.editor.redo')"
            @mousedown.prevent
            @click="execWordCmd('redo')"
          >
            <q-icon name="redo" size="16px" />
          </button>
        </div>
      </template>

      <!-- ==================== Excel 工具组 ==================== -->
      <template v-if="kind === 'xlsx'">
        <template v-if="editing">
          <span class="ofc-ribbon__sep" aria-hidden="true" />
          <div class="ofc-ribbon__grp">
            <button
              type="button"
              class="ofc-rbtn"
              :class="{ 'ofc-rbtn--on': activeCellObj?.style?.bold }"
              :title="t('library.editor.bold')"
              @click="toggleExcelStyle('bold')"
            >
              <q-icon name="format_bold" size="16px" />
            </button>
            <button
              type="button"
              class="ofc-rbtn"
              :class="{ 'ofc-rbtn--on': activeCellObj?.style?.italic }"
              :title="t('library.editor.italic')"
              @click="toggleExcelStyle('italic')"
            >
              <q-icon name="format_italic" size="16px" />
            </button>
            <button
              type="button"
              class="ofc-rbtn"
              :class="{ 'ofc-rbtn--on': activeCellObj?.style?.align === 'left' }"
              :title="t('library.office.alignLeft')"
              @click="setExcelAlign('left')"
            >
              <q-icon name="format_align_left" size="16px" />
            </button>
            <button
              type="button"
              class="ofc-rbtn"
              :class="{ 'ofc-rbtn--on': activeCellObj?.style?.align === 'center' }"
              :title="t('library.office.alignCenter')"
              @click="setExcelAlign('center')"
            >
              <q-icon name="format_align_center" size="16px" />
            </button>
            <button
              type="button"
              class="ofc-rbtn"
              :class="{ 'ofc-rbtn--on': activeCellObj?.style?.align === 'right' }"
              :title="t('library.office.alignRight')"
              @click="setExcelAlign('right')"
            >
              <q-icon name="format_align_right" size="16px" />
            </button>
            <button type="button" class="ofc-rbtn" :title="t('library.office.highlight')">
              <q-icon name="format_color_fill" size="16px" />
              <q-menu anchor="bottom left" self="top left">
                <div class="ofc-palette">
                  <button
                    v-for="c in HIGHLIGHT_COLORS"
                    :key="c"
                    type="button"
                    class="ofc-swatch"
                    :style="{ backgroundColor: c }"
                    @click="setExcelFill(c)"
                  />
                </div>
              </q-menu>
            </button>
          </div>
          <span class="ofc-ribbon__sep" aria-hidden="true" />
          <div class="ofc-ribbon__grp">
            <button type="button" class="ofc-rbtn" :title="t('library.office.addRow')" @click="insertExcelRow">
              <q-icon name="playlist_add" size="16px" />
            </button>
            <button type="button" class="ofc-rbtn" :title="t('library.office.delRow')" @click="deleteExcelRow">
              <q-icon name="playlist_remove" size="16px" />
            </button>
            <button type="button" class="ofc-rbtn" :title="t('library.office.addCol')" @click="insertExcelCol">
              <q-icon name="view_column" size="16px" />
            </button>
            <button type="button" class="ofc-rbtn" :title="t('library.office.delCol')" @click="deleteExcelCol">
              <q-icon name="delete_sweep" size="16px" />
            </button>
          </div>
        </template>
        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <div class="ofc-search-inline">
            <q-icon name="search" size="14px" />
            <input
              v-model="sheetFilter"
              type="text"
              class="ofc-search-inline__in"
              :placeholder="t('library.preview.sheetFilter')"
            />
            <button v-if="sheetFilter" type="button" class="ofc-search-inline__clr" @click="sheetFilter = ''">
              <q-icon name="close" size="13px" />
            </button>
          </div>
        </div>
      </template>

      <!-- ==================== PowerPoint 工具组 ==================== -->
      <template v-if="kind === 'pptx'">
        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <button
            type="button"
            class="ofc-rbtn"
            :disabled="activeSlideIdx <= 0"
            :title="t('library.office.prevSlide')"
            @click="activeSlideIdx = Math.max(0, activeSlideIdx - 1)"
          >
            <q-icon name="chevron_left" size="18px" />
          </button>
          <span class="ofc-ribbon__stat lb-mono">{{ activeSlideIdx + 1 }} / {{ pptSlides.length || 1 }}</span>
          <button
            type="button"
            class="ofc-rbtn"
            :disabled="activeSlideIdx >= pptSlides.length - 1"
            :title="t('library.office.nextSlide')"
            @click="activeSlideIdx = Math.min(pptSlides.length - 1, activeSlideIdx + 1)"
          >
            <q-icon name="chevron_right" size="18px" />
          </button>
        </div>

        <template v-if="editing">
          <span class="ofc-ribbon__sep" aria-hidden="true" />
          <div class="ofc-ribbon__grp">
            <button type="button" class="ofc-rbtn" :title="t('library.office.addSlide')" @click="addPptSlide">
              <q-icon name="add_to_photos" size="16px" />
            </button>
            <button type="button" class="ofc-rbtn" :title="t('library.office.dupSlide')" @click="duplicatePptSlide">
              <q-icon name="content_copy" size="15px" />
            </button>
            <button
              type="button"
              class="ofc-rbtn"
              :disabled="pptSlides.length <= 1"
              :title="t('library.office.delSlide')"
              @click="deletePptSlide"
            >
              <q-icon name="delete_outline" size="16px" />
            </button>
          </div>

          <template v-if="selectedPptTextEl">
            <span class="ofc-ribbon__sep" aria-hidden="true" />
            <div class="ofc-ribbon__grp">
              <button
                type="button"
                class="ofc-rbtn"
                :title="t('library.office.fontSmaller')"
                @click="adjustPptFontSize(-2)"
              >
                <q-icon name="text_decrease" size="16px" />
              </button>
              <button
                type="button"
                class="ofc-rbtn"
                :title="t('library.office.fontLarger')"
                @click="adjustPptFontSize(2)"
              >
                <q-icon name="text_increase" size="16px" />
              </button>
              <button
                type="button"
                class="ofc-rbtn"
                :class="{ 'ofc-rbtn--on': selectedPptPara?.bold }"
                :title="t('library.editor.bold')"
                @click="togglePptParaProp('bold')"
              >
                <q-icon name="format_bold" size="16px" />
              </button>
              <button
                type="button"
                class="ofc-rbtn"
                :class="{ 'ofc-rbtn--on': selectedPptPara?.italic }"
                :title="t('library.editor.italic')"
                @click="togglePptParaProp('italic')"
              >
                <q-icon name="format_italic" size="16px" />
              </button>
              <button
                type="button"
                class="ofc-rbtn"
                :title="t('library.office.alignLeft')"
                @click="setPptParaAlign('left')"
              >
                <q-icon name="format_align_left" size="16px" />
              </button>
              <button
                type="button"
                class="ofc-rbtn"
                :title="t('library.office.alignCenter')"
                @click="setPptParaAlign('center')"
              >
                <q-icon name="format_align_center" size="16px" />
              </button>
              <button type="button" class="ofc-rbtn" :title="t('library.office.textColor')">
                <q-icon name="format_color_text" size="16px" />
                <q-menu anchor="bottom left" self="top left">
                  <div class="ofc-palette">
                    <button
                      v-for="c in TEXT_COLORS"
                      :key="c"
                      type="button"
                      class="ofc-swatch"
                      :style="{ backgroundColor: c }"
                      @click="setPptParaColor(c)"
                    />
                  </div>
                </q-menu>
              </button>
            </div>
          </template>
        </template>

        <span class="ofc-ribbon__sep" aria-hidden="true" />
        <div class="ofc-ribbon__grp">
          <button
            type="button"
            class="ofc-rbtn"
            :class="{ 'ofc-rbtn--on': showNotes }"
            :title="t('library.office.notes')"
            @click="showNotes = !showNotes"
          >
            <q-icon name="speaker_notes" size="16px" />
          </button>
          <button type="button" class="ofc-rbtn" :title="t('library.office.slideshow')" @click="slideshowOpen = true">
            <q-icon name="slideshow" size="17px" />
            <span>{{ t('library.office.slideshow') }}</span>
          </button>
        </div>
      </template>

      <span class="lb-sp" />

      <!-- 右侧通用：打印 + 缩放 -->
      <div class="ofc-ribbon__grp">
        <button
          v-if="kind === 'docx'"
          type="button"
          class="ofc-rbtn"
          :title="t('library.office.print')"
          @click="printWordPages"
        >
          <q-icon name="print" size="16px" />
        </button>
        <button
          type="button"
          class="ofc-rbtn"
          :disabled="zoom <= 60"
          :title="t('library.office.zoomOut')"
          @click="zoom = Math.max(60, zoom - 10)"
        >
          <q-icon name="remove" size="15px" />
        </button>
        <button
          type="button"
          class="ofc-rbtn ofc-rbtn--zoom lb-mono"
          :title="t('library.office.zoomReset')"
          @click="zoom = 100"
        >
          {{ zoom }}%
        </button>
        <button
          type="button"
          class="ofc-rbtn"
          :disabled="zoom >= 180"
          :title="t('library.office.zoomIn')"
          @click="zoom = Math.min(180, zoom + 10)"
        >
          <q-icon name="add" size="15px" />
        </button>
      </div>
    </div>

    <!-- ==================== 1. WORD 视图：导航窗格 + 标尺 + A4 纸张画布 ==================== -->
    <template v-if="kind === 'docx' && docxModel">
      <div class="ofc-word-stage">
        <!-- 左侧文档结构图（可层级折叠大纲 + 一键全折/全展 + 收起侧栏） -->
        <aside v-if="showOutline" class="ofc-word-nav" :aria-label="t('library.office.outline')">
          <div class="ofc-word-nav__head">
            <span>{{ t('library.office.outline') }}</span>
            <span class="lb-sp" />
            <button
              v-if="collapsibleHeadingIds.length"
              type="button"
              class="ofc-word-nav__hbtn"
              :title="
                allHeadingsCollapsed ? t('library.office.outlineExpandAll') : t('library.office.outlineCollapseAll')
              "
              :aria-label="
                allHeadingsCollapsed ? t('library.office.outlineExpandAll') : t('library.office.outlineCollapseAll')
              "
              @click="toggleAllHeadings"
            >
              <q-icon :name="allHeadingsCollapsed ? 'unfold_more' : 'unfold_less'" size="15px" />
            </button>
            <button
              type="button"
              class="ofc-word-nav__hbtn"
              :title="t('library.office.outlineHide')"
              :aria-label="t('library.office.outlineHide')"
              @click="showOutline = false"
            >
              <q-icon name="chevron_left" size="16px" />
            </button>
          </div>
          <div v-if="visibleOutlineItems.length" class="ofc-word-nav__list" role="tree">
            <div
              v-for="item in visibleOutlineItems"
              :key="item.id"
              class="ofc-word-nav__row"
              role="treeitem"
              :aria-expanded="item.hasChildren ? !item.collapsed : undefined"
              :style="{ paddingLeft: `${(item.depth - 1) * 12 + 6}px` }"
            >
              <button
                v-if="item.hasChildren"
                type="button"
                class="ofc-word-nav__tog"
                :title="t('library.office.outlineToggleSection')"
                :aria-label="t('library.office.outlineToggleSection')"
                @click.stop="toggleHeadingFold(item.id)"
              >
                <q-icon :name="item.collapsed ? 'chevron_right' : 'expand_more'" size="15px" />
              </button>
              <span v-else class="ofc-word-nav__tog-spacer" aria-hidden="true" />
              <button type="button" class="ofc-word-nav__it" :title="item.text" @click="scrollToWordHeading(item.id)">
                <span class="ofc-word-nav__txt">{{ item.text }}</span>
                <small class="lb-mono">{{ item.page }}</small>
              </button>
            </div>
          </div>
          <p v-else class="ofc-word-nav__empty">{{ t('library.office.outlineEmpty') }}</p>
        </aside>

        <!-- 右侧标尺 + 铺满无侧隙纸张画布 -->
        <div ref="wordScrollRef" class="ofc-word-desk">
          <!-- 顶部水平标尺 -->
          <div class="ofc-ruler" aria-hidden="true">
            <div class="ofc-ruler__track" :style="{ width: zoom > 100 ? `${zoom}%` : '100%' }">
              <span v-for="cm in 19" :key="cm" class="ofc-ruler__tick">{{ cm * 2 }}</span>
            </div>
          </div>

          <!-- 多页 A4 纸面栈 -->
          <div ref="wordPagesRootRef" class="ofc-papers">
            <article v-for="(pageHtml, pIdx) in wordPages" :key="pIdx" class="ofc-paper" :style="wordPaperStyle">
              <!-- eslint-disable vue/no-v-html -->
              <div
                class="ofc-paper__content"
                :contenteditable="editing ? 'true' : 'false'"
                spellcheck="false"
                @input="onWordDomInput"
                v-html="pageHtml"
              />
              <!-- eslint-enable vue/no-v-html -->
              <footer class="ofc-paper__foot lb-mono" aria-hidden="true">
                {{ t('library.office.pageOf', { cur: pIdx + 1, total: wordPages.length }) }}
              </footer>
            </article>
          </div>
        </div>
      </div>

      <!-- Word 底部状态栏 -->
      <footer class="ofc-statusbar">
        <span>{{ editing ? t('library.office.editMode') : t('library.office.readMode') }}</span>
        <span class="ofc-statusbar__sep">·</span>
        <span class="lb-mono">{{
          t('library.office.wordStats', { pages: wordPages.length, chars: wordCharCount })
        }}</span>
        <span class="lb-sp" />
        <span class="lb-mono">{{ zoom }}%</span>
      </footer>
    </template>

    <!-- ==================== 2. EXCEL 视图：公式栏 + 冻结行列网格 + 底部工作表标签 ==================== -->
    <template v-else-if="kind === 'xlsx' && xlsxModel && activeExcelSheet">
      <!-- 公式编辑栏 -->
      <div class="ofc-fxbar" :aria-label="t('library.office.formulaBar')">
        <div class="ofc-fxbar__coord lb-mono" :title="t('library.office.cellLabel')">
          {{ activeCellCoord }}
        </div>
        <span class="ofc-fxbar__fx lb-mono" aria-hidden="true">fx</span>
        <input
          ref="formulaInputRef"
          v-model="formulaDraft"
          type="text"
          class="ofc-fxbar__in lb-mono"
          :readonly="!editing"
          :placeholder="editing ? t('library.office.formulaPlaceholder') : ''"
          @keydown.enter.prevent="commitFormulaBar"
          @blur="onFormulaBarBlur"
        />
      </div>

      <!-- 电子表格主网格 -->
      <div class="ofc-grid-wrap" :style="{ fontSize: `${Math.round(12.5 * (zoom / 100))}px` }">
        <table class="ofc-grid">
          <thead>
            <tr>
              <th class="ofc-grid__corner" />
              <th
                v-for="ci in activeExcelSheet.colCount"
                :key="ci"
                class="ofc-grid__colh lb-mono"
                :class="{ 'ofc-grid__colh--on': ci - 1 === activeCell.c }"
                :style="{ width: `${Math.round((activeExcelSheet.colWidthsPx[ci - 1] ?? 104) * (zoom / 100))}px` }"
              >
                {{ colLabel(ci - 1) }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rIdx in visibleExcelRowIndices" :key="rIdx">
              <th class="ofc-grid__rowh lb-mono" :class="{ 'ofc-grid__rowh--on': rIdx === activeCell.r }">
                {{ rIdx + 1 }}
              </th>
              <template v-for="(cell, cIdx) in activeExcelSheet.cells[rIdx]" :key="cIdx">
                <td
                  v-if="cell.merge !== 'hidden'"
                  class="ofc-grid__td"
                  :class="{
                    'ofc-grid__td--on': rIdx === activeCell.r && cIdx === activeCell.c,
                    'ofc-grid__td--num': cell.type === 'n',
                  }"
                  :colspan="typeof cell.merge === 'object' ? cell.merge.colSpan : undefined"
                  :rowspan="typeof cell.merge === 'object' ? cell.merge.rowSpan : undefined"
                  :style="excelCellStyle(cell)"
                  @click="selectExcelCell(rIdx, cIdx)"
                  @dblclick="beginInlineCellEdit(rIdx, cIdx)"
                >
                  <input
                    v-if="inlineEditingCell && inlineEditingCell.r === rIdx && inlineEditingCell.c === cIdx"
                    ref="inlineCellInputRef"
                    v-model="inlineCellDraft"
                    type="text"
                    class="ofc-grid__editor"
                    @keydown.enter.prevent="commitInlineCell(1, 0)"
                    @keydown.tab.prevent="commitInlineCell(0, 1)"
                    @keydown.esc.prevent="cancelInlineCell"
                    @blur="commitInlineCell(0, 0)"
                  />
                  <span v-else class="ofc-grid__val">{{ cell.display }}</span>
                  <span
                    v-if="rIdx === activeCell.r && cIdx === activeCell.c"
                    class="ofc-grid__handle"
                    aria-hidden="true"
                  />
                </td>
              </template>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Excel 底部工作表标签栏 + 统计 -->
      <footer class="ofc-sheetbar">
        <div class="ofc-sheetbar__tabs" role="tablist">
          <button
            v-for="(s, idx) in xlsxModel.sheets"
            :key="s.path + idx"
            type="button"
            role="tab"
            class="ofc-sheettab"
            :class="{ 'ofc-sheettab--on': idx === activeSheetIdx }"
            :aria-selected="idx === activeSheetIdx"
            @click="switchExcelSheet(idx)"
            @dblclick="editing && renameExcelSheet(idx)"
          >
            {{ s.name }}
          </button>
          <button
            v-if="editing"
            type="button"
            class="ofc-sheetbar__add"
            :title="t('library.office.addSheet')"
            @click="addExcelSheet"
          >
            <q-icon name="add" size="15px" />
          </button>
          <button
            v-if="editing"
            type="button"
            class="ofc-sheetbar__add"
            :title="t('library.office.renameSheet')"
            @click="renameExcelSheet(activeSheetIdx)"
          >
            <q-icon name="drive_file_rename_outline" size="14px" />
          </button>
        </div>
        <span class="lb-sp" />
        <span v-if="activeCellObj?.formula" class="ofc-sheetbar__tag lb-mono">
          {{ t('library.office.cellFormulaTag') }}: ={{ activeCellObj.formula }}
        </span>
        <span class="lb-mono">{{
          t('library.preview.sheetStats', { rows: visibleExcelRowIndices.length, cols: activeExcelSheet.colCount })
        }}</span>
      </footer>
    </template>

    <!-- ==================== 3. POWERPOINT 视图：左侧缩略图胶片栏 + 16:9 舞台 + 备注 ==================== -->
    <template v-else-if="kind === 'pptx' && pptxModel && currentSlide">
      <div class="ofc-ppt-main">
        <!-- 左侧幻灯片缩略图栏 -->
        <aside class="ofc-ppt-rail">
          <button
            v-for="(slide, idx) in pptSlides"
            :key="slide.path + idx"
            type="button"
            class="ofc-ppt-thumb"
            :class="{ 'ofc-ppt-thumb--on': idx === activeSlideIdx }"
            @click="selectPptSlide(idx)"
          >
            <span class="ofc-ppt-thumb__num lb-mono">{{ idx + 1 }}</span>
            <div
              class="ofc-ppt-thumb__card"
              :style="{ aspectRatio: String(pptxModel.aspectRatio), backgroundColor: slide.bgHex }"
            >
              <strong class="ofc-ppt-thumb__t">{{ slide.title }}</strong>
              <span class="ofc-ppt-thumb__sub">{{ slideThumbPreview(slide) }}</span>
            </div>
          </button>
        </aside>

        <!-- 中央幻灯片画布 + 底部备注 -->
        <div class="ofc-ppt-center">
          <div class="ofc-ppt-desk" @click.self="selectedElementIdx = -1">
            <div
              class="ofc-slide-canvas"
              :style="{
                width: `${Math.round(820 * (zoom / 100))}px`,
                aspectRatio: String(pptxModel.aspectRatio),
                backgroundColor: currentSlide.bgHex,
              }"
            >
              <template v-for="(el, eIdx) in currentSlide.elements" :key="eIdx">
                <!-- 文本框形状 -->
                <div
                  v-if="el.kind === 'text'"
                  class="ofc-slide-el ofc-slide-el--text"
                  :class="{
                    'ofc-slide-el--editable': editing,
                    'ofc-slide-el--sel': editing && selectedElementIdx === eIdx,
                  }"
                  :style="{
                    left: `${el.xPct}%`,
                    top: `${el.yPct}%`,
                    width: `${el.wPct}%`,
                    minHeight: `${el.hPct}%`,
                    backgroundColor: el.fillHex || undefined,
                    borderColor: el.borderHex || undefined,
                  }"
                  @click.stop="selectPptElement(eIdx)"
                >
                  <div
                    v-for="(para, pIdx) in el.paragraphs"
                    :key="pIdx"
                    class="ofc-slide-para"
                    :contenteditable="editing ? 'true' : 'false'"
                    spellcheck="false"
                    :style="{
                      textAlign: para.align,
                      fontSize: `${Math.max(10, Math.round(para.fontSizePt * (zoom / 100) * 0.85))}px`,
                      fontWeight: para.bold ? '700' : '400',
                      fontStyle: para.italic ? 'italic' : 'normal',
                      color: para.colorHex,
                    }"
                    @focus="onFocusPptPara(eIdx, pIdx)"
                    @blur="onBlurPptPara(el, pIdx, $event)"
                  >
                    {{ para.bullet ? `• ${para.text}` : para.text }}
                  </div>
                </div>

                <!-- 图片元素 -->
                <img
                  v-else-if="el.kind === 'image'"
                  class="ofc-slide-el ofc-slide-el--img"
                  :src="el.dataUrl"
                  alt=""
                  :style="{
                    left: `${el.xPct}%`,
                    top: `${el.yPct}%`,
                    width: `${el.wPct}%`,
                    height: `${el.hPct}%`,
                  }"
                />

                <!-- 表格元素 -->
                <div
                  v-else-if="el.kind === 'table'"
                  class="ofc-slide-el ofc-slide-el--tbl"
                  :style="{
                    left: `${el.xPct}%`,
                    top: `${el.yPct}%`,
                    width: `${el.wPct}%`,
                  }"
                >
                  <table class="ofc-ppt-table">
                    <tbody>
                      <tr v-for="(rCells, ri) in el.rows" :key="ri">
                        <td
                          v-for="(cText, ci) in rCells"
                          :key="ci"
                          :contenteditable="editing ? 'true' : 'false'"
                          spellcheck="false"
                          @blur="onBlurPptTableCell(el, ri, ci, $event)"
                        >
                          {{ cText }}
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </template>
            </div>
          </div>

          <!-- 演讲者备注栏 -->
          <div v-if="showNotes" class="ofc-ppt-notes">
            <div class="ofc-ppt-notes__lbl">{{ t('library.office.notes') }}</div>
            <textarea
              v-model="currentSlide.notes"
              class="ofc-ppt-notes__in"
              :readonly="!editing"
              :placeholder="t('library.office.notesPlaceholder')"
              @input="dirty = true"
            />
          </div>
        </div>
      </div>

      <footer class="ofc-statusbar">
        <span>{{ editing ? t('library.office.editMode') : t('library.office.readMode') }}</span>
        <span class="ofc-statusbar__sep">·</span>
        <span class="lb-mono">{{
          t('library.office.slideOf', { cur: activeSlideIdx + 1, total: pptSlides.length })
        }}</span>
        <span class="ofc-statusbar__sep">·</span>
        <span class="ofc-statusbar__title">{{ currentSlide.title }}</span>
        <span class="lb-sp" />
        <span class="lb-mono">{{ zoom }}%</span>
      </footer>

      <!-- 全屏放映遮罩 -->
      <Teleport to="body">
        <div
          v-if="slideshowOpen"
          class="ofc-slideshow"
          tabindex="0"
          role="dialog"
          aria-modal="true"
          @click="advanceSlideshow(1)"
          @keydown.esc.stop="slideshowOpen = false"
          @keydown.right.prevent="advanceSlideshow(1)"
          @keydown.space.prevent="advanceSlideshow(1)"
          @keydown.left.prevent="advanceSlideshow(-1)"
        >
          <div class="ofc-slideshow__top" @click.stop>
            <span class="lb-mono">{{
              t('library.office.slideOf', { cur: activeSlideIdx + 1, total: pptSlides.length })
            }}</span>
            <button type="button" class="ofc-rbtn" @click="slideshowOpen = false">
              <q-icon name="fullscreen_exit" size="18px" />
              <span>{{ t('library.office.exitSlideshow') }}</span>
            </button>
          </div>
          <div
            class="ofc-slide-canvas ofc-slide-canvas--show"
            :style="{
              aspectRatio: String(pptxModel.aspectRatio),
              backgroundColor: currentSlide.bgHex,
            }"
            @click.stop="advanceSlideshow(1)"
          >
            <template v-for="(el, eIdx) in currentSlide.elements" :key="eIdx">
              <div
                v-if="el.kind === 'text'"
                class="ofc-slide-el ofc-slide-el--text"
                :style="{
                  left: `${el.xPct}%`,
                  top: `${el.yPct}%`,
                  width: `${el.wPct}%`,
                  minHeight: `${el.hPct}%`,
                  backgroundColor: el.fillHex || undefined,
                }"
              >
                <div
                  v-for="(para, pIdx) in el.paragraphs"
                  :key="pIdx"
                  class="ofc-slide-para"
                  :style="{
                    textAlign: para.align,
                    fontSize: `${Math.round(para.fontSizePt * 1.25)}px`,
                    fontWeight: para.bold ? '700' : '400',
                    fontStyle: para.italic ? 'italic' : 'normal',
                    color: para.colorHex,
                  }"
                >
                  {{ para.bullet ? `• ${para.text}` : para.text }}
                </div>
              </div>
              <img
                v-else-if="el.kind === 'image'"
                class="ofc-slide-el ofc-slide-el--img"
                :src="el.dataUrl"
                alt=""
                :style="{ left: `${el.xPct}%`, top: `${el.yPct}%`, width: `${el.wPct}%`, height: `${el.hPct}%` }"
              />
              <div
                v-else-if="el.kind === 'table'"
                class="ofc-slide-el ofc-slide-el--tbl"
                :style="{ left: `${el.xPct}%`, top: `${el.yPct}%`, width: `${el.wPct}%` }"
              >
                <table class="ofc-ppt-table">
                  <tbody>
                    <tr v-for="(rCells, ri) in el.rows" :key="ri">
                      <td v-for="(cText, ci) in rCells" :key="ci">{{ cText }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </template>
          </div>
        </div>
      </Teleport>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { confirm } from '../../../composables/useAppConfirm';
import { prompt } from '../../../composables/useAppPrompt';
import { colLabel, type OfficeKind } from '../office';
import {
  cellCoordOf,
  parseDocxArchive,
  parsePptxArchive,
  parseXlsxArchive,
  printWordDocument,
  serializeDocxArchive,
  serializePptxArchive,
  serializeXlsxArchive,
  updateXlsxCellInput,
  type DocxDocument,
  type PptxPresentation,
  type PptxSlide,
  type PptxSlideElement,
  type XlsxCell,
  type XlsxWorkbook,
} from '../officeSuite';

const props = defineProps<{
  kind: OfficeKind;
  blob: Blob;
  fileName: string;
  saving: boolean;
}>();

const emit = defineEmits<{
  saveBlob: [blob: Blob];
  dirtyChange: [dirty: boolean];
  editingChange: [editing: boolean];
  parseError: [];
}>();

const { t } = useI18n();

const editing = ref(false);
const dirty = ref(false);
const zoom = ref(100);
const showOutline = ref(true);
const showNotes = ref(false);
const slideshowOpen = ref(false);

watch(dirty, (v) => emit('dirtyChange', v));
watch(editing, (v) => emit('editingChange', v));

const WORD_FONTS = [
  { value: 'Microsoft YaHei', labelKey: 'library.office.fontYahei' },
  { value: 'SimSun', labelKey: 'library.office.fontSong' },
  { value: 'SimHei', labelKey: 'library.office.fontHei' },
  { value: 'KaiTi', labelKey: 'library.office.fontKai' },
  { value: 'Arial', labelKey: 'library.office.fontArial' },
  { value: 'Times New Roman', labelKey: 'library.office.fontTimes' },
] as const;

const WORD_SIZES = [9, 10, 11, 12, 14, 16, 18, 22, 26, 32] as const;
const TEXT_COLORS = ['#0f172a', '#1e3a8a', '#0284c7', '#15803d', '#b45309', '#dc2626', '#7e22ce', '#64748b'];
const HIGHLIGHT_COLORS = ['#fef08a', '#bbf7d0', '#bae6fd', '#fed7aa', '#fecdd3', '#e9d5ff', '#f1f5f9', '#ffffff'];

// ==================== 模型加载 ====================

const docxModel = ref<DocxDocument | null>(null);
const wordPages = ref<string[]>([]);
const wordPagesRootRef = ref<HTMLElement | null>(null);
const wordScrollRef = ref<HTMLElement | null>(null);
const wordCharCount = ref(0);
const collapsedHeadingIds = ref<Set<string>>(new Set());

const xlsxModel = ref<XlsxWorkbook | null>(null);
const activeSheetIdx = ref(0);
const sheetFilter = ref('');
const activeCell = ref<{ r: number; c: number }>({ r: 0, c: 0 });
const formulaDraft = ref('');
const formulaInputRef = ref<HTMLInputElement | null>(null);
const inlineEditingCell = ref<{ r: number; c: number } | null>(null);
const inlineCellDraft = ref('');
const inlineCellInputRef = ref<HTMLInputElement[] | HTMLInputElement | null>(null);

const pptxModel = ref<PptxPresentation | null>(null);
const activeSlideIdx = ref(0);
const selectedElementIdx = ref(-1);
const selectedParaIdx = ref(0);

let parseSeq = 0;
async function parseCurrentBlob() {
  const seq = ++parseSeq;
  editing.value = false;
  dirty.value = false;
  docxModel.value = null;
  xlsxModel.value = null;
  pptxModel.value = null;
  inlineEditingCell.value = null;
  selectedElementIdx.value = -1;

  try {
    const buf = await props.blob.arrayBuffer();
    if (seq !== parseSeq) return;

    if (props.kind === 'docx') {
      const parsed = await parseDocxArchive(buf);
      if (seq !== parseSeq) return;
      docxModel.value = parsed;
      wordPages.value = [...parsed.pages];
      collapsedHeadingIds.value = new Set();
      showOutline.value = parsed.headings.length > 0;
      void nextTick(recountWordChars);
    } else if (props.kind === 'xlsx') {
      const parsed = await parseXlsxArchive(buf);
      if (seq !== parseSeq) return;
      xlsxModel.value = parsed;
      activeSheetIdx.value = 0;
      sheetFilter.value = '';
      selectExcelCell(0, 0);
    } else if (props.kind === 'pptx') {
      const parsed = await parsePptxArchive(buf);
      if (seq !== parseSeq) return;
      pptxModel.value = parsed;
      activeSlideIdx.value = 0;
      showNotes.value = parsed.slides.some((s) => !!s.notes);
    }
  } catch {
    if (seq === parseSeq) emit('parseError');
  }
}

watch(
  () => [props.blob, props.kind],
  () => void parseCurrentBlob(),
  { immediate: true },
);

// ==================== 编辑生命周期 ====================

function startEdit() {
  editing.value = true;
  if (props.kind === 'docx') {
    void nextTick(() => {
      const firstPage = wordPagesRootRef.value?.querySelector<HTMLElement>('.ofc-paper__content');
      firstPage?.focus();
    });
  }
}

async function requestStopEdit() {
  if (dirty.value) {
    const ok = await confirm({
      title: t('library.preview.leaveTitle'),
      message: t('library.preview.leaveMsg'),
      tone: 'danger',
      confirmLabel: t('library.preview.leaveOk'),
    });
    if (!ok) return;
    await parseCurrentBlob();
    return;
  }
  inlineEditingCell.value = null;
  editing.value = false;
}

async function buildEditedBlob(): Promise<Blob | null> {
  if (props.kind === 'docx' && docxModel.value && wordPagesRootRef.value) {
    return serializeDocxArchive(docxModel.value, wordPagesRootRef.value);
  }
  if (props.kind === 'xlsx' && xlsxModel.value) {
    if (inlineEditingCell.value) commitInlineCell(0, 0);
    return serializeXlsxArchive(xlsxModel.value);
  }
  if (props.kind === 'pptx' && pptxModel.value) {
    return serializePptxArchive(pptxModel.value);
  }
  return null;
}

async function saveNow() {
  if (!editing.value || !dirty.value || props.saving) return;
  const out = await buildEditedBlob();
  if (!out) return;
  emit('saveBlob', out);
}

function markSavedClean() {
  dirty.value = false;
}

function onSuiteKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    if (editing.value) {
      e.preventDefault();
      void saveNow();
    }
    return;
  }
  if (props.kind === 'xlsx' && !inlineEditingCell.value && document.activeElement !== formulaInputRef.value) {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      moveExcelSelection(1, 0);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      moveExcelSelection(-1, 0);
    } else if (e.key === 'ArrowRight' || e.key === 'Tab') {
      e.preventDefault();
      moveExcelSelection(0, 1);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      moveExcelSelection(0, -1);
    } else if (editing.value && (e.key === 'Enter' || e.key === 'F2')) {
      e.preventDefault();
      beginInlineCellEdit(activeCell.value.r, activeCell.value.c);
    } else if (editing.value && (e.key === 'Delete' || e.key === 'Backspace')) {
      e.preventDefault();
      applyExcelCellValue(activeCell.value.r, activeCell.value.c, '');
    }
  }
}

function onGlobalSlideshowKey(e: KeyboardEvent) {
  if (!slideshowOpen.value) return;
  if (e.key === 'Escape') slideshowOpen.value = false;
  else if (e.key === 'ArrowRight' || e.key === ' ' || e.key === 'PageDown') {
    e.preventDefault();
    advanceSlideshow(1);
  } else if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
    e.preventDefault();
    advanceSlideshow(-1);
  }
}

onMounted(() => window.addEventListener('keydown', onGlobalSlideshowKey));
onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalSlideshowKey));

// ==================== Word 操作 ====================

type OutlineViewItem = {
  id: string;
  text: string;
  page: number;
  level: number;
  depth: number;
  hasChildren: boolean;
  collapsed: boolean;
};

const outlineMetaList = computed<OutlineViewItem[]>(() => {
  const list = docxModel.value?.headings ?? [];
  if (!list.length) return [];
  const minLv = Math.min(...list.map((h) => h.level));
  return list.map((h, idx) => {
    const next = list[idx + 1];
    const hasChildren = !!next && next.level > h.level;
    return {
      id: h.id,
      text: h.text,
      page: h.page,
      level: h.level,
      depth: Math.max(1, h.level - minLv + 1),
      hasChildren,
      collapsed: collapsedHeadingIds.value.has(h.id),
    };
  });
});

const collapsibleHeadingIds = computed(() => outlineMetaList.value.filter((x) => x.hasChildren).map((x) => x.id));

const allHeadingsCollapsed = computed(
  () =>
    collapsibleHeadingIds.value.length > 0 &&
    collapsibleHeadingIds.value.every((id) => collapsedHeadingIds.value.has(id)),
);

const visibleOutlineItems = computed<OutlineViewItem[]>(() => {
  const out: OutlineViewItem[] = [];
  let hiddenUnderLevel: number | null = null;
  for (const item of outlineMetaList.value) {
    if (hiddenUnderLevel !== null) {
      if (item.level > hiddenUnderLevel) continue;
      hiddenUnderLevel = null;
    }
    out.push(item);
    if (item.hasChildren && item.collapsed) {
      hiddenUnderLevel = item.level;
    }
  }
  return out;
});

function toggleHeadingFold(id: string) {
  const next = new Set(collapsedHeadingIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  collapsedHeadingIds.value = next;
}

function toggleAllHeadings() {
  if (allHeadingsCollapsed.value) {
    collapsedHeadingIds.value = new Set();
  } else {
    collapsedHeadingIds.value = new Set(collapsibleHeadingIds.value);
  }
}

const wordPaperStyle = computed(() => {
  const ps = docxModel.value?.pageSetup;
  if (!ps) return {};
  const scale = zoom.value / 100;
  return {
    width: zoom.value > 100 ? `${zoom.value}%` : '100%',
    minHeight: `${Math.round(ps.minHeightPx * scale)}px`,
    padding: `${Math.round(28 * scale)}px ${Math.round(32 * scale)}px`,
    fontSize: `${(11 * scale).toFixed(1)}pt`,
  };
});

function recountWordChars() {
  const txt = wordPagesRootRef.value?.innerText ?? '';
  wordCharCount.value = txt.replace(/\s+/g, '').length;
}

function onWordDomInput() {
  dirty.value = true;
  recountWordChars();
}

function scrollToWordHeading(id: string) {
  const target = wordPagesRootRef.value?.querySelector<HTMLElement>(`#${CSS.escape(id)}`);
  target?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function execWordCmd(cmd: string, val?: string) {
  document.execCommand(cmd, false, val);
  dirty.value = true;
  recountWordChars();
}

function onWordBlockStyle(tag: string) {
  document.execCommand('formatBlock', false, `<${tag}>`);
  dirty.value = true;
}

function onWordFontFamily(family: string) {
  document.execCommand('fontName', false, family);
  dirty.value = true;
}

function onWordFontSize(pt: number) {
  const sel = window.getSelection();
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return;
  const range = sel.getRangeAt(0);
  const span = document.createElement('span');
  span.style.fontSize = `${pt}pt`;
  try {
    range.surroundContents(span);
  } catch {
    const frag = range.extractContents();
    span.appendChild(frag);
    range.insertNode(span);
  }
  dirty.value = true;
}

function insertWordTable() {
  const tableHtml =
    '<table class="ofc-docx-tbl"><tbody>' +
    '<tr><td><p><br></p></td><td><p><br></p></td><td><p><br></p></td></tr>' +
    '<tr><td><p><br></p></td><td><p><br></p></td><td><p><br></p></td></tr>' +
    '<tr><td><p><br></p></td><td><p><br></p></td><td><p><br></p></td></tr>' +
    '</tbody></table><p><br></p>';
  document.execCommand('insertHTML', false, tableHtml);
  dirty.value = true;
}

function mutateWordTable(op: 'addRow' | 'addCol') {
  const sel = window.getSelection();
  const anchor = sel?.anchorNode;
  const el = (anchor?.nodeType === Node.ELEMENT_NODE ? anchor : anchor?.parentElement) as HTMLElement | null;
  const td = el?.closest('td, th') as HTMLTableCellElement | null;
  const tr = td?.closest('tr');
  const tbl = td?.closest('table');
  if (!td || !tr || !tbl) return;
  if (op === 'addRow') {
    const newRow = tbl.insertRow(tr.rowIndex + 1);
    const cols = tr.cells.length || 1;
    for (let i = 0; i < cols; i++) {
      const c = newRow.insertCell();
      c.innerHTML = '<p><br></p>';
    }
  } else {
    const colIdx = td.cellIndex + 1;
    for (const row of Array.from(tbl.rows)) {
      const c = row.insertCell(Math.min(colIdx, row.cells.length));
      c.innerHTML = '<p><br></p>';
    }
  }
  dirty.value = true;
}

function appendWordPage() {
  if (wordPagesRootRef.value) {
    // Capture current in-DOM edits before pushing a new page reactive slot
    const existing = Array.from(wordPagesRootRef.value.querySelectorAll<HTMLElement>('.ofc-paper__content')).map(
      (n) => n.innerHTML,
    );
    wordPages.value = [...existing, '<p><br></p>'];
  } else {
    wordPages.value.push('<p><br></p>');
  }
  dirty.value = true;
  void nextTick(() => {
    const pages = wordPagesRootRef.value?.querySelectorAll<HTMLElement>('.ofc-paper__content');
    const last = pages?.[pages.length - 1];
    last?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    last?.focus();
  });
}

function printWordPages() {
  if (wordPagesRootRef.value) {
    printWordDocument(wordPagesRootRef.value, props.fileName);
  }
}

// ==================== Excel 操作 ====================

const activeExcelSheet = computed(() => xlsxModel.value?.sheets[activeSheetIdx.value] ?? null);
const activeCellCoord = computed(() => cellCoordOf(activeCell.value.r, activeCell.value.c));
const activeCellObj = computed(() => activeExcelSheet.value?.cells[activeCell.value.r]?.[activeCell.value.c] ?? null);

const visibleExcelRowIndices = computed(() => {
  const sheet = activeExcelSheet.value;
  if (!sheet) return [];
  const q = sheetFilter.value.trim().toLowerCase();
  const allIndices = Array.from({ length: sheet.rowCount }, (_, i) => i);
  if (!q) return allIndices;
  return allIndices.filter((r) => sheet.cells[r]?.some((c) => c.display.toLowerCase().includes(q)));
});

function excelCellStyle(cell: XlsxCell): Record<string, string> {
  const st = cell.style;
  if (!st) return {};
  const out: Record<string, string> = {};
  if (st.bold) out.fontWeight = '700';
  if (st.italic) out.fontStyle = 'italic';
  if (st.colorHex) out.color = st.colorHex;
  if (st.bgHex) out.backgroundColor = st.bgHex;
  if (st.align) out.textAlign = st.align;
  if (st.wrap) out.whiteSpace = 'pre-wrap';
  return out;
}

function selectExcelCell(r: number, c: number) {
  if (inlineEditingCell.value && (inlineEditingCell.value.r !== r || inlineEditingCell.value.c !== c)) {
    commitInlineCell(0, 0);
  }
  activeCell.value = { r, c };
  const cell = activeExcelSheet.value?.cells[r]?.[c];
  formulaDraft.value = cell?.formula ? `=${cell.formula}` : (cell?.raw ?? '');
}

function moveExcelSelection(dr: number, dc: number) {
  const sheet = activeExcelSheet.value;
  if (!sheet) return;
  const nr = Math.min(sheet.rowCount - 1, Math.max(0, activeCell.value.r + dr));
  const nc = Math.min(sheet.colCount - 1, Math.max(0, activeCell.value.c + dc));
  selectExcelCell(nr, nc);
}

function applyExcelCellValue(r: number, c: number, val: string) {
  const sheet = activeExcelSheet.value;
  if (!sheet) return;
  const prev = sheet.cells[r]?.[c];
  const prevRaw = prev?.formula ? `=${prev.formula}` : (prev?.raw ?? '');
  if (prevRaw === val) return;
  updateXlsxCellInput(sheet, r, c, val);
  dirty.value = true;
  if (r === activeCell.value.r && c === activeCell.value.c) {
    const updated = sheet.cells[r]?.[c];
    formulaDraft.value = updated?.formula ? `=${updated.formula}` : (updated?.raw ?? '');
  }
}

function commitFormulaBar() {
  if (!editing.value) return;
  applyExcelCellValue(activeCell.value.r, activeCell.value.c, formulaDraft.value);
}

function onFormulaBarBlur() {
  if (editing.value) commitFormulaBar();
}

function beginInlineCellEdit(r: number, c: number) {
  if (!editing.value) return;
  selectExcelCell(r, c);
  const cell = activeExcelSheet.value?.cells[r]?.[c];
  inlineCellDraft.value = cell?.formula ? `=${cell.formula}` : (cell?.raw ?? '');
  inlineEditingCell.value = { r, c };
  void nextTick(() => {
    const el = Array.isArray(inlineCellInputRef.value) ? inlineCellInputRef.value[0] : inlineCellInputRef.value;
    el?.focus();
    el?.select();
  });
}

function commitInlineCell(dr: number, dc: number) {
  const cur = inlineEditingCell.value;
  if (!cur) return;
  inlineEditingCell.value = null;
  applyExcelCellValue(cur.r, cur.c, inlineCellDraft.value);
  if (dr !== 0 || dc !== 0) {
    moveExcelSelection(dr, dc);
  }
}

function cancelInlineCell() {
  inlineEditingCell.value = null;
}

function toggleExcelStyle(prop: 'bold' | 'italic') {
  const cell = activeCellObj.value;
  if (!cell) return;
  cell.style = { ...cell.style, [prop]: !cell.style?.[prop] };
  dirty.value = true;
}

function setExcelAlign(align: 'left' | 'center' | 'right') {
  const cell = activeCellObj.value;
  if (!cell) return;
  cell.style = { ...cell.style, align };
  dirty.value = true;
}

function setExcelFill(hex: string) {
  const cell = activeCellObj.value;
  if (!cell) return;
  cell.style = { ...cell.style, bgHex: hex };
  dirty.value = true;
}

function insertExcelRow() {
  const sheet = activeExcelSheet.value;
  if (!sheet) return;
  const at = activeCell.value.r + 1;
  const blankRow: XlsxCell[] = Array.from({ length: sheet.colCount }, () => ({ raw: '', display: '', type: '' }));
  sheet.cells.splice(at, 0, blankRow);
  sheet.rowCount += 1;
  dirty.value = true;
}

function deleteExcelRow() {
  const sheet = activeExcelSheet.value;
  if (!sheet || sheet.rowCount <= 1) return;
  sheet.cells.splice(activeCell.value.r, 1);
  sheet.rowCount -= 1;
  selectExcelCell(Math.min(activeCell.value.r, sheet.rowCount - 1), activeCell.value.c);
  dirty.value = true;
}

function insertExcelCol() {
  const sheet = activeExcelSheet.value;
  if (!sheet) return;
  const at = activeCell.value.c + 1;
  for (const row of sheet.cells) {
    row.splice(at, 0, { raw: '', display: '', type: '' });
  }
  sheet.colWidthsPx.splice(at, 0, 104);
  sheet.colCount += 1;
  dirty.value = true;
}

function deleteExcelCol() {
  const sheet = activeExcelSheet.value;
  if (!sheet || sheet.colCount <= 1) return;
  const at = activeCell.value.c;
  for (const row of sheet.cells) {
    row.splice(at, 1);
  }
  sheet.colWidthsPx.splice(at, 1);
  sheet.colCount -= 1;
  selectExcelCell(activeCell.value.r, Math.min(at, sheet.colCount - 1));
  dirty.value = true;
}

function switchExcelSheet(idx: number) {
  if (inlineEditingCell.value) commitInlineCell(0, 0);
  activeSheetIdx.value = idx;
  selectExcelCell(0, 0);
}

function addExcelSheet() {
  const wb = xlsxModel.value;
  if (!wb) return;
  const nextNum = wb.sheets.length + 1;
  const name = `Sheet${nextNum}`;
  const rowCount = 25;
  const colCount = 10;
  wb.sheets.push({
    name,
    path: `xl/worksheets/sheet${nextNum}_${Date.now() % 1000}.xml`,
    relId: `rIdAuto${nextNum}_${Date.now() % 1000}`,
    sheetId: String(100 + nextNum),
    rowCount,
    colCount,
    colWidthsPx: Array.from({ length: colCount }, () => 104),
    rowHeightsPx: {},
    merges: [],
    cells: Array.from({ length: rowCount }, () =>
      Array.from({ length: colCount }, () => ({ raw: '', display: '', type: '' as const })),
    ),
  });
  activeSheetIdx.value = wb.sheets.length - 1;
  selectExcelCell(0, 0);
  dirty.value = true;
}

async function renameExcelSheet(idx: number) {
  const sheet = xlsxModel.value?.sheets[idx];
  if (!sheet) return;
  const val = await prompt({
    title: t('library.office.renameSheet'),
    label: t('library.office.sheetNamePrompt'),
    defaultValue: sheet.name,
    required: true,
    confirmLabel: t('library.dialog.save'),
  });
  const trimmed = val?.trim() ?? '';
  if (!trimmed || trimmed === sheet.name) return;
  sheet.name = trimmed.slice(0, 31);
  dirty.value = true;
}

// ==================== PowerPoint 操作 ====================

const pptSlides = computed(() => pptxModel.value?.slides ?? []);
const currentSlide = computed(() => pptSlides.value[activeSlideIdx.value] ?? null);

const selectedPptTextEl = computed(() => {
  const el = currentSlide.value?.elements[selectedElementIdx.value];
  return el?.kind === 'text' ? el : null;
});

const selectedPptPara = computed(() => selectedPptTextEl.value?.paragraphs[selectedParaIdx.value] ?? null);

function slideThumbPreview(slide: PptxSlide): string {
  for (const el of slide.elements) {
    if (el.kind === 'text' && !el.isTitle) {
      const line = el.paragraphs.map((p) => p.text.trim()).find(Boolean);
      if (line) return line.slice(0, 36);
    }
  }
  return '';
}

function selectPptSlide(idx: number) {
  activeSlideIdx.value = idx;
  selectedElementIdx.value = -1;
}

function selectPptElement(eIdx: number) {
  if (!editing.value) return;
  selectedElementIdx.value = eIdx;
  selectedParaIdx.value = 0;
}

function onFocusPptPara(eIdx: number, pIdx: number) {
  selectedElementIdx.value = eIdx;
  selectedParaIdx.value = pIdx;
}

function onBlurPptPara(el: Extract<PptxSlideElement, { kind: 'text' }>, pIdx: number, ev: FocusEvent) {
  if (!editing.value) return;
  const target = ev.target as HTMLElement;
  const rawText = (target.innerText ?? '').replace(/^•\s*/, '').trimEnd();
  const para = el.paragraphs[pIdx];
  if (!para || para.text === rawText) return;
  para.text = rawText;
  if (el.isTitle && currentSlide.value && pIdx === 0 && rawText.trim()) {
    currentSlide.value.title = rawText.trim();
  }
  dirty.value = true;
}

function onBlurPptTableCell(el: Extract<PptxSlideElement, { kind: 'table' }>, ri: number, ci: number, ev: FocusEvent) {
  if (!editing.value) return;
  const nextVal = ((ev.target as HTMLElement).innerText ?? '').trim();
  if (el.rows[ri]?.[ci] === nextVal) return;
  if (el.rows[ri]) {
    el.rows[ri]![ci] = nextVal;
    dirty.value = true;
  }
}

function adjustPptFontSize(delta: number) {
  const para = selectedPptPara.value;
  if (!para) return;
  para.fontSizePt = Math.min(72, Math.max(10, para.fontSizePt + delta));
  dirty.value = true;
}

function togglePptParaProp(prop: 'bold' | 'italic') {
  const para = selectedPptPara.value;
  if (!para) return;
  para[prop] = !para[prop];
  dirty.value = true;
}

function setPptParaAlign(align: 'left' | 'center' | 'right') {
  const para = selectedPptPara.value;
  if (!para) return;
  para.align = align;
  dirty.value = true;
}

function setPptParaColor(hex: string) {
  const para = selectedPptPara.value;
  if (!para) return;
  para.colorHex = hex;
  dirty.value = true;
}

function addPptSlide() {
  const pres = pptxModel.value;
  if (!pres) return;
  const nextN = pres.slides.length + 1;
  const uid = `${nextN}_${Date.now() % 10000}`;
  const titleText = t('library.office.newSlideTitle');
  const bodyText = t('library.office.newSlideBody');
  const newSlide: PptxSlide = {
    path: `ppt/slides/slide_new_${uid}.xml`,
    relId: `rIdSlide_${uid}`,
    slideNum: nextN,
    title: titleText,
    bgHex: '#ffffff',
    notes: '',
    elements: [
      {
        kind: 'text',
        shapeIdx: 0,
        isTitle: true,
        xPct: 7,
        yPct: 8,
        wPct: 86,
        hPct: 16,
        fillHex: '',
        borderHex: '',
        paragraphs: [
          {
            text: titleText,
            align: 'left',
            fontSizePt: 28,
            bold: true,
            italic: false,
            colorHex: '#0f172a',
            bullet: false,
          },
        ],
      },
      {
        kind: 'text',
        shapeIdx: 1,
        isTitle: false,
        xPct: 7,
        yPct: 28,
        wPct: 86,
        hPct: 54,
        fillHex: '',
        borderHex: '',
        paragraphs: [
          {
            text: bodyText,
            align: 'left',
            fontSizePt: 18,
            bold: false,
            italic: false,
            colorHex: '#334155',
            bullet: true,
          },
        ],
      },
    ],
  };
  pres.slides.splice(activeSlideIdx.value + 1, 0, newSlide);
  activeSlideIdx.value += 1;
  dirty.value = true;
}

function duplicatePptSlide() {
  const pres = pptxModel.value;
  const cur = currentSlide.value;
  if (!pres || !cur) return;
  const uid = `${pres.slides.length + 1}_${Date.now() % 10000}`;
  const clonedElements: PptxSlideElement[] = cur.elements
    .filter((e) => e.kind === 'text')
    .map((e, idx) => ({
      ...e,
      shapeIdx: idx,
      paragraphs: e.paragraphs.map((p) => ({ ...p })),
    }));
  pres.slides.splice(activeSlideIdx.value + 1, 0, {
    path: `ppt/slides/slide_dup_${uid}.xml`,
    relId: `rIdDup_${uid}`,
    slideNum: pres.slides.length + 1,
    title: cur.title,
    bgHex: cur.bgHex,
    notes: cur.notes,
    elements: clonedElements,
  });
  activeSlideIdx.value += 1;
  dirty.value = true;
}

function deletePptSlide() {
  const pres = pptxModel.value;
  if (!pres || pres.slides.length <= 1) return;
  pres.slides.splice(activeSlideIdx.value, 1);
  activeSlideIdx.value = Math.min(activeSlideIdx.value, pres.slides.length - 1);
  selectedElementIdx.value = -1;
  dirty.value = true;
}

function advanceSlideshow(delta: number) {
  const total = pptSlides.value.length;
  if (!total) return;
  const next = activeSlideIdx.value + delta;
  if (next >= total) {
    slideshowOpen.value = false;
    return;
  }
  activeSlideIdx.value = Math.max(0, next);
}

defineExpose({
  startEdit,
  requestStopEdit,
  saveNow,
  markSavedClean,
  isEditing: () => editing.value,
  isDirty: () => dirty.value,
});
</script>
