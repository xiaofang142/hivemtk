<script setup>
import PageHeader from '../components/PageHeader.vue'
import WorkflowSection from '../components/WorkflowSection.vue'
</script>

<template>
  <div>
    <PageHeader
      kicker="业务流程"
      :title="['消息从入站到回执', '的处理链路']"
      :gradient-index="1"
      subtitle="展示 HiveMTK 当前消息总线的典型处理路径：接入校验、协议归一、消息落库、路由处理、出站投递与 ack 回执。"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '业务流程' }]"
    />
    <WorkflowSection />
  </div>
</template>
