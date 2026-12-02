<script setup>
import PageHeader from '../components/PageHeader.vue'
import ArchitectureDiagram from '../components/ArchitectureDiagram.vue'
import ToolchainSection from '../components/ToolchainSection.vue'
</script>

<template>
  <div>
    <PageHeader
      kicker="技术架构"
      :title="['后端分层与', '消息总线实现']"
      :gradient-index="1"
      subtitle="展示 HiveMTK 用户端当前可核对的技术实现：Go 五层架构、统一入站、消息落点、HTTP outbox 投递与模块注册。"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '技术架构' }]"
    />
    <ArchitectureDiagram />
    <ToolchainSection />
  </div>
</template>
