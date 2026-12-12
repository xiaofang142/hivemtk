<template>
  <div class="guide-container">
    <h1 class="guide-title">
      {{ $t('邮件营销使用指南') }}
    </h1>
    <div class="guide-intro">
      <p>欢迎使用邮件营销服务！本指南将引导您完成从 SMTP 配置到邮件发送的完整流程。</p>
    </div>

    <el-steps
      :active="activeStep"
      finish-status="success"
      align-center
      class="steps-container"
    >
      <el-step
        v-for="item in steps"
        :key="item.title"
        :title="item.title"
        :description="item.description"
      />
    </el-steps>

    <el-row
      :gutter="20"
      class="step-cards"
    >
      <el-col
        v-for="(item, idx) in steps"
        :key="idx"
        :span="6"
      >
        <el-card
          shadow="hover"
          class="step-card"
          :class="{ active: activeStep === idx }"
          @click="activeStep = idx"
        >
          <h3>{{ item.title }}</h3>
          <p class="desc">
            {{ item.description }}
          </p>
          <ul>
            <li
              v-for="(d, i) in item.details"
              :key="i"
            >
              {{ d }}
            </li>
          </ul>
          <el-button
            type="primary"
            link
            @click.stop="goTo(item.path)"
          >
            {{ $t('前往操作') }} <el-icon><ArrowRight /></el-icon>
          </el-button>
        </el-card>
      </el-col>
    </el-row>

    <el-alert
      :title="$t('常见问题')"
      type="info"
      :closable="false"
      show-icon
      class="faq"
    >
      <p><strong>Q: SMTP 验证失败？</strong> 请检查发件人邮箱、授权码是否正确，并确认邮箱已开启 SMTP 服务。</p>
      <p><strong>Q: 邮件进入垃圾箱？</strong> {{ $t('建议使用企业域名邮箱，避免营销话术，并合理设置发送频率。') }}</p>
      <p><strong>Q: 发送速度太慢？</strong> {{ t('businessCopy.email.guide.sendingLimits') }}</p>
    </el-alert>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

const router = useRouter()
const { t } = useI18n()
const activeStep = ref(0)

const steps = computed(() => [
  {
    title: t('businessCopy.email.guide.senderTitle'),
    description: t('businessCopy.email.guide.senderDescription'),
    details: [
      t('businessCopy.email.guide.senderOpen'),
      t('businessCopy.email.guide.senderCredentials'),
      t('businessCopy.email.guide.senderSave')
    ],
    path: '/email/smtp'
  },
  {
    title: t('businessCopy.email.guide.recipientsTitle'),
    description: t('businessCopy.email.guide.recipientsDescription'),
    details: [
      t('businessCopy.email.guide.recipientsOpen'),
      t('businessCopy.email.guide.recipientsInput'),
      t('businessCopy.email.guide.recipientsSender')
    ],
    path: '/email'
  },
  {
    title: t('businessCopy.email.guide.draftTitle'),
    description: t('businessCopy.email.guide.draftDescription'),
    details: [
      t('businessCopy.email.guide.draftOpen'),
      t('businessCopy.email.guide.draftSave'),
      t('businessCopy.email.guide.draftSend')
    ],
    path: '/email/drafts'
  },
  {
    title: t('businessCopy.email.guide.sendTitle'),
    description: t('businessCopy.email.guide.sendDescription'),
    details: [
      t('businessCopy.email.guide.sendConfirm'),
      t('businessCopy.email.guide.sendRecords'),
      t('businessCopy.email.guide.sendTrace')
    ],
    path: '/email'
  }
])

const goTo = (path) => {
  router.push(path).catch(() => {})
}
</script>

<style scoped>
.guide-container {
  max-width: 1200px;
  margin: 0 auto;
  padding: 20px;
}
.guide-title {
  text-align: center;
  margin-bottom: 20px;
  color: #333;
}
.guide-intro {
  background-color: #f0f7ff;
  padding: 15px 20px;
  border-radius: 8px;
  margin-bottom: 20px;
  border: 1px solid #e1f0ff;
}
.steps-container {
  margin-bottom: 30px;
}
.step-cards {
  margin-bottom: 30px;
}
.step-card {
  cursor: pointer;
  transition: all 0.2s;
  height: 100%;
}
.step-card.active {
  border-color: #4F46E5;
  box-shadow: 0 4px 12px rgba(64, 158, 255, 0.15);
}
.step-card h3 {
  margin-top: 0;
  color: #303133;
}
.step-card .desc {
  color: #606266;
  font-size: 13px;
  margin: 8px 0;
}
.step-card ul {
  padding-left: 18px;
  color: #606266;
  font-size: 13px;
  line-height: 1.8;
}
.faq {
  margin-top: 20px;
}
.faq p {
  margin: 4px 0;
  line-height: 1.6;
}
</style>
