<template>
  <el-menu-item
    v-if="menu.children?.length === 1 && !menu.children[0].children?.length && (!menu.path || menu.path === menu.children[0].path)"
    :index="menu.children[0].path"
  >
    <el-icon><component :is="resolveRouteIcon(menu.icon || menu.children[0].icon || 'Document')" /></el-icon>
    <span>{{ t('menu.' + menu.key) }}</span>
  </el-menu-item>
  <el-sub-menu
    v-else-if="menu.children && menu.children.length > 0"
    :index="menu.key || menu.path"
    popper-class="sidebar-menu-popper"
  >
    <template #title>
      <el-icon><component :is="resolveRouteIcon(menu.icon)" /></el-icon>
      <span
        v-if="menu.path"
        class="submenu-label-link"
        role="link"
        tabindex="0"
        @click="navigateGroup"
        @keydown.enter="navigateGroup"
      >{{ t('menu.' + menu.key) }}</span>
      <span v-else>{{ t('menu.' + menu.key) }}</span>
    </template>

    <template
      v-for="item in menu.children"
      :key="item.path || item.key"
    >
      <sub-menu-item :menu="item" />
    </template>
  </el-sub-menu>

  <el-menu-item
    v-else
    :index="menu.path"
  >
    <el-icon><component :is="resolveRouteIcon(menu.icon || 'Document')" /></el-icon>
    <span>{{ t('menu.' + menu.key) }}</span>
  </el-menu-item>
</template>

<script setup>
import { getCurrentInstance } from 'vue'
import { resolveRouteIcon } from '@/utils/iconMap'

import i18n from '@/i18n'
const t = i18n.global.t
const instance = getCurrentInstance()

const props = defineProps({
  menu: {
    type: Object,
    required: true
  }
})

const navigateGroup = (event) => {
  if (!props.menu.path) return
  event.stopPropagation()
  event.preventDefault()
  instance?.appContext.config.globalProperties.$router?.push(props.menu.path)
}
</script>

<style lang="scss" scoped>
:deep(.el-menu .el-sub-menu .el-menu-item) {
  padding-left: 50px !important;
  min-width: 200px;
}

:deep(.el-sub-menu .el-menu-item) {
  background-color: transparent;
}

:deep(.el-sub-menu .el-menu-item:hover) {
  background-color: rgba(255, 255, 255, 0.06);
}

:deep(.el-menu .el-sub-menu .el-sub-menu .el-menu-item) {
  padding-left: 70px !important;
}

:deep(.el-sub-menu .el-sub-menu__title) {
  padding-left: $spacing-lg !important;
}

:deep(.el-menu .el-sub-menu .el-sub-menu .el-sub-menu__title) {
  padding-left: 50px !important;
}

/* 确保三级菜单子菜单正确展开 */
:deep(.el-sub-menu .el-sub-menu .el-menu) {
  background-color: transparent;
}
</style>
