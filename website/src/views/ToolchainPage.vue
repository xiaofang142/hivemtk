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
      subtitle="了解 Go 五层架构、渠道接入、统一消息处理、数据存储与 HTTP outbox 投递。"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '技术架构' }]"
    />
    <ArchitectureDiagram />
    <ToolchainSection />
  </div>
</template>
