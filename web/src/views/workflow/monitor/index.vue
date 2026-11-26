<script setup lang="ts">
import { useButtonAuth } from '@/composables/useButtonAuth'
import InstanceList from '../components/InstanceList.vue'

const can = useButtonAuth()
</script>

<template>
  <InstanceList monitor :can-force-cancel="can('cancel')" :can-retry="can('retry')" />
</template>
