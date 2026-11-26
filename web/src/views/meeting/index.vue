<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { JoinPrefs } from '@/utils/meeting'
import MeetingLobby from './components/MeetingLobby.vue'
import MeetingRoom from './components/MeetingRoom.vue'

const route = useRoute()
const router = useRouter()

/** 会议号放在 ?room= 中，复制地址栏即为入会链接 */
const roomId = computed(() => (typeof route.query.room === 'string' && /^\d{9}$/.test(route.query.room) ? route.query.room : ''))
/** 从大厅进入时直接入会；通过链接打开时先显示入会设置 */
const autoJoin = ref<JoinPrefs | null>(null)

function enter(id: string, prefs: JoinPrefs) {
  autoJoin.value = prefs
  router.push({ query: { ...route.query, room: id } })
}

function backToLobby() {
  autoJoin.value = null
  const { room: _room, ...rest } = route.query
  router.replace({ query: rest })
}
</script>

<template>
  <MeetingRoom v-if="roomId" :key="roomId" :room-id="roomId" :auto-join="autoJoin" @leave="backToLobby" />
  <MeetingLobby v-else @enter="enter" />
</template>
