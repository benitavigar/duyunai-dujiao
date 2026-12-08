<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminSiteConnection } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { getLocalizedText } from '@/utils/format'

const props = defineProps<{ connection: AdminSiteConnection }>()
const { t } = useI18n()
const open = ref(false)
const busy = ref(false)
const mode = ref('order')
const reference = ref('')
const account = ref('')
const kind = ref<'chatgpt' | 'claude'>('chatgpt')
const confirmed = ref(false)
const result = ref<Record<string, unknown> | null>(null)
const products = ref<string[]>([])
const catalogPage = ref(1)
const catalogTotal = ref(0)
const error = ref('')
const submitted = ref(false)
const isHHYY = computed(() => props.connection.protocol === 'hhyy')
const ops = computed(() => isHHYY.value ? ['order', 'card', 'catalog', 'receipt', 'redeem'] : ['order', 'card'])
const isCatalog = computed(() => mode.value === 'catalog')
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i
const canSubmit = computed(() => !busy.value && (isCatalog.value || reference.value.trim()) &&
  (mode.value !== 'redeem' || (confirmed.value && uuid.test(account.value.trim()))))
const pageSize = 50

const reset = () => {
  reference.value = ''
  account.value = ''
  confirmed.value = false
  result.value = null
  products.value = []
  catalogPage.value = 1
  catalogTotal.value = 0
  error.value = ''
  submitted.value = false
}

const changeMode = (op: string) => {
  if (busy.value) return
  reset()
  mode.value = op
}

const show = () => {
  reset()
  mode.value = 'order'
  open.value = true
}

const setOpen = (next: boolean) => {
  if (busy.value) return
  open.value = next
  if (!next) reset()
}

const run = async (page = 1) => {
  if (!canSubmit.value) return
  const op = mode.value
  busy.value = true
  error.value = ''
  submitted.value = false
  result.value = null
  products.value = []
  const id = props.connection.id
  const value = reference.value.trim()
  try {
    if (op === 'catalog') {
      const res = await adminAPI.getUpstreamProducts({ connection_id: id, page, page_size: pageSize })
      products.value = (res.data.data?.items ?? []).map((p: { title: Record<string,string> }) => getLocalizedText(p.title))
      catalogPage.value = page
      catalogTotal.value = res.data.data?.total ?? 0
    } else {
      const res = op === 'order' ? await adminAPI.supplierOrderStatus(id, value)
        : op === 'card' ? await adminAPI.supplierCardStatus(id, value)
        : op === 'receipt' ? await adminAPI.supplierReceipt(id, value)
        : await adminAPI.supplierRedeem(id, { cdk: value, kind: kind.value, account_ref: account.value.trim(), confirmed: confirmed.value })
      result.value = res.data.data ?? {}
    }
    submitted.value = true
  } catch {
    error.value = t(op === 'redeem' ? 'siteConnections.supplier.checkReceipt' : 'siteConnections.supplier.failed')
  } finally {
    // Any further attempt after a submit is a receipt query. Allow no blind retry.
    if (op === 'redeem') {
      mode.value = 'receipt'
      confirmed.value = false
      account.value = ''
    }
    busy.value = false
  }
}
</script>

<template>
  <Button size="sm" variant="outline" @click="show">{{ t('siteConnections.supplier.tools') }}</Button>
  <Dialog :open="open" @update:open="setOpen">
    <DialogScrollContent class="max-w-lg" @interact-outside.prevent>
      <DialogHeader><DialogTitle>{{ connection.name }} · {{ t('siteConnections.supplier.tools') }}</DialogTitle></DialogHeader>
      <div class="flex flex-wrap gap-2">
        <Button v-for="op in ops" :key="op" type="button" size="sm" :variant="mode === op ? 'default' : 'outline'" :disabled="busy" @click="changeMode(op)">{{ t('siteConnections.supplier.' + op) }}</Button>
      </div>
      <form class="space-y-4" @submit.prevent="run()">
        <label v-if="!isCatalog" class="block space-y-2 text-sm">
          <span>{{ t(mode === 'order' ? 'siteConnections.supplier.orderNo' : 'siteConnections.supplier.cardCode') }}</span>
          <Input v-model="reference" :type="mode === 'order' ? 'text' : 'password'" required maxlength="256" :disabled="busy" autocomplete="off" @update:model-value="confirmed = false" />
        </label>
        <template v-if="mode === 'redeem'">
          <label class="block space-y-2 text-sm">
            <span>{{ t('siteConnections.supplier.kind') }}</span>
            <select v-model="kind" class="block h-9 w-full rounded border bg-background px-3" :disabled="busy" @change="confirmed = false">
              <option value="chatgpt">ChatGPT</option><option value="claude">Claude</option>
            </select>
          </label>
          <label class="block space-y-2 text-sm"><span>{{ kind === 'claude' ? 'Organization UUID' : 'Account UUID' }}</span>
            <Input v-model="account" required maxlength="36" autocomplete="off" :disabled="busy" @update:model-value="confirmed = false" />
          </label>
          <label class="flex items-start gap-2 text-sm">
            <input v-model="confirmed" type="checkbox" required :disabled="busy" class="mt-1" />
            {{ t('siteConnections.supplier.consent') }}
          </label>
        </template>
        <Button type="submit" :disabled="!canSubmit">{{ t(mode === 'redeem' ? 'siteConnections.supplier.redeem' : 'siteConnections.supplier.query') }}</Button>
      </form>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div v-if="isCatalog && submitted" class="space-y-2 text-sm">
        <ul class="space-y-1"><li v-for="(item, index) in products" :key="index">{{ item }}</li></ul>
        <p v-if="!products.length">{{ t('siteConnections.empty') }}</p>
        <div v-if="catalogTotal > pageSize" class="flex items-center gap-3">
          <Button size="sm" variant="outline" :disabled="busy || catalogPage <= 1" @click="run(catalogPage - 1)">←</Button>
          <span>{{ catalogPage }} / {{ Math.ceil(catalogTotal / pageSize) }}</span>
          <Button size="sm" variant="outline" :disabled="busy || catalogPage * pageSize >= catalogTotal" @click="run(catalogPage + 1)">→</Button>
        </div>
      </div>
      <dl v-if="result" class="space-y-1 text-sm" aria-live="polite">
        <template v-for="key in ['state', 'status', 'order_no', 'reference_id', 'final', 'success', 'verification_required', 'manual_review', 'card_released']" :key="key">
          <div v-if="result[key] != null && result[key] !== '' && (key !== 'success' || result.final)" class="flex gap-3">
            <dt class="text-muted-foreground">{{ t('siteConnections.supplier.' + key) }}</dt>
            <dd class="break-all">{{ typeof result[key] === 'boolean' ? t(result[key] ? 'admin.common.yes' : 'admin.common.no') : result[key] }}</dd>
          </div>
        </template>
      </dl>
    </DialogScrollContent>
  </Dialog>
</template>
