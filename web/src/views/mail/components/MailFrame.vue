<script setup lang="ts">
/**
 * 在 sandbox iframe 中展示邮件 HTML：脚本、表单、弹窗和顶层跳转全部被禁止，
 * 即使后端清理遗漏，邮件内容也无法读取管理端的 Token 或调用接口。
 * 只放开 allow-same-origin：部分内嵌浏览器（Electron webview 等）不绘制不透明源的 srcdoc 帧；
 * 绝不能再加 allow-scripts，两者同时存在时帧内脚本可以移除自身的 sandbox
 */
defineProps<{ html: string; height?: string }>()
</script>

<template>
  <iframe
    class="mail-frame"
    sandbox="allow-same-origin"
    referrerpolicy="no-referrer"
    title="邮件预览"
    :srcdoc="html"
    :style="{ height: height ?? '100%' }"
  />
</template>

<style scoped>
.mail-frame {
  display: block;
  width: 100%;
  min-height: 240px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: #fff;
}
</style>
