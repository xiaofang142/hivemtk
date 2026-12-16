<template>
  <div class="guide-container">
    <el-card>
      <template #header>
        <span>{{ $t('系统使用指南') }}</span>
      </template>

      <el-row :gutter="20">
        <el-col
          v-for="step in steps"
          :key="step.path"
          :xs="24"
          :sm="12"
        >
          <el-card
            shadow="hover"
            class="step-card"
          >
            <h3>{{ t(step.title) }}</h3>
            <ul>
              <li
                v-for="(item, i) in step.details"
                :key="i"
              >
                {{ item }}
              </li>
            </ul>
            <el-button
              type="primary"
              link
              @click="goTo(step.path)"
            >
              {{ t('前往操作') }} <el-icon><ArrowRight /></el-icon>
            </el-button>
          </el-card>
        </el-col>
      </el-row>
    </el-card>
  </div>
</template>

<script setup>
import { ArrowRight } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { useRouter, isNavigationFailure, NavigationFailureType } from 'vue-router'

const { t } = useI18n()

const router = useRouter()

const steps = [
  {
    title: 'menu.systemObsConfig',
    details: [
      '选择本地存储或云存储服务商',
      '填写配置并选择默认存储'
    ],
    path: '/system/obs-config'
  },
  {
    title: 'menu.systemMaterialLibrary',
    details: [
      '选择或新建分类，上传图片、视频、音频或文档',
      '按分类、类型或名称查找素材，复制素材链接'
    ],
    path: '/system/material-library'
  },
  {
    title: 'menu.douyinCard',
    details: [
      '创建或编辑抖音卡片',
      '在卡片列表中复制链接'
    ],
    path: '/douyinCard'
  },
  {
    title: 'menu.ragProduct',
    details: [
      '查看产品列表并编辑产品信息',
      '配置产品使用的模型和参数'
    ],
    path: '/system/rag-product'
  }
]

const goTo = async path => {
  try {
    const failure = await router.push(path)
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) {
      ElMessage.error(t('操作失败'))
    }
  } catch {
    ElMessage.error(t('操作失败'))
  }
}
</script>

<style scoped>
.guide-container {
  padding: 20px;
}
.step-card {
  margin-bottom: 20px;
  min-height: 200px;
}
.step-card h3 {
  margin: 0 0 10px;
  color: #303133;
}
.step-card ul {
  padding-left: 20px;
  color: #606266;
  margin-bottom: 12px;
}
.step-card li {
  margin-bottom: 6px;
}
</style>
