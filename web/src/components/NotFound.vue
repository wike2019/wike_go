<template>
  <el-result icon="warning" title="404" sub-title="页面不存在，或对应的页面文件尚未创建">
    <template #extra>
      <el-button type="primary" @click="$router.push('/')">返回首页</el-button>
    </template>
  </el-result>
</template>
