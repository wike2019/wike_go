<script setup lang="ts">
import { useButtonAuth } from '@/composables/useButtonAuth'
import TaskList from '../components/TaskList.vue'

const can = useButtonAuth()
</script>

<template>
  <TaskList :can-batch="can('batchApprove')" />
</template>
