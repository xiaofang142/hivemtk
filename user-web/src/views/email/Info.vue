<template>
  <div class="email-providers-container">
    <h2>{{ t('businessCopy.email.providerReferenceTitle') }}</h2>
    <p>{{ t('businessCopy.email.providerReferenceDescription') }}</p>
    <el-table
      :data="filteredProviders"
      border
      stripe
      style="width: 100%"
    >
      <el-table-column
        prop="name"
        :label="$t('名称')"
        width="120"
        fixed
      />
      <el-table-column
        prop="vendor"
        :label="$t('厂家')"
        width="120"
      />
      <el-table-column
        :label="$t('SMTP 服务器')"
        width="180"
      >
        <template #default="{ row }">
          <el-tag>{{ row.smtp }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column
        label="端口"
        width="120"
      >
        <template #default="{ row }">
          <div class="port-badges">
            <el-tag
              v-for="port in row.ports"
              :key="port.value"
              :type="getPortType(port.type)"
            >
              {{ port.value }}
            </el-tag>
          </div>
        </template>
      </el-table-column>
      <el-table-column
        label="认证要求"
        min-width="220"
      >
        <template #default="{ row }">
          <div class="auth-notes">
            <el-popover
              placement="top"
              width="300"
              trigger="hover"
            >
              <template #reference>
                <el-icon
                  :size="18"
                  style="margin-right: 8px"
                >
                  <InfoFilled />
                </el-icon>
              </template>
              <div class="popover-content">
                <p
                  v-for="(note, idx) in row.authNotes"
                  :key="idx"
                >
                  {{ note }}
                </p>
              </div>
            </el-popover>
            <span>{{ row.authSummary }}</span>
            <el-link
              v-if="row.authHelpUrl"
              :href="row.authHelpUrl"
              target="_blank"
              rel="noopener noreferrer"
              type="primary"
            >
              {{ t('businessCopy.email.gmail.help') }}
            </el-link>
          </div>
        </template>
      </el-table-column>
      <el-table-column
        label="注册地址"
        min-width="200"
      >
        <template #default="{ row }">
          <el-link
            type="primary"
            :href="row.registerUrl"
            target="_blank"
          >
            {{ row.registerUrl }}
          </el-link>
        </template>
      </el-table-column>
      <el-table-column
        label="操作"
        width="120"
        fixed="right"
      >
        <template #default="{ row }">
          <el-button
            type="primary"
            size="small"
            @click="goRegister(row)"
          >
            前往注册
          </el-button>
        </template>
      </el-table-column>
    </el-table>
  </div>
</template>

<script setup>
import { useI18n } from 'vue-i18n'
import { computed, ref } from 'vue'
import { InfoFilled } from '@element-plus/icons-vue'
import { buildEmailProviderCatalog } from '@/config/emailProviderCatalog'

const { t } = useI18n()

const searchText = ref('')

const emailProviders = computed(() => buildEmailProviderCatalog(t))

const filteredProviders = computed(() => {
  if (!searchText.value) return emailProviders.value
  const query = searchText.value.toLowerCase()
  return emailProviders.value.filter(
    provider =>
      provider.name.toLowerCase().includes(query) ||
      provider.vendor.toLowerCase().includes(query) ||
      provider.smtp.toLowerCase().includes(query)
  )
});

const getPortType = type => {
  const types = { ssl: 'success', tls: 'warning', plain: 'info' }
  return types[type] || ''
};

const goRegister = provider => {
  window.open(provider.registerUrl, '_blank')
};
</script>

<style scoped>
.email-providers-container {
  max-width: 1400px;
  margin: 0 auto;
  padding: 10px;
}

.search-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 20px;
}

.search-card {
  margin-bottom: 20px;
}

.port-badges .el-tag {
  margin-right: 5px;
  margin-bottom: 5px;
}

.auth-notes {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.notes-section {
  margin-top: 25px;
}

.notes-section ul {
  margin: 10px 0 0 20px;
}

.popover-content p {
  margin: 5px 0;
  line-height: 1.5;
}
</style>
