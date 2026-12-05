<script setup>
import { onMounted, ref } from 'vue'
import logo from '../../docs/logo.svg'
import { ask, getSettings, saveSettings } from './api'

const token = ref(sessionStorage.getItem('admin-token') || '')
const authenticated = ref(false)
const busy = ref(false)
const asking = ref(false)
const error = ref('')
const notice = ref('')
const answer = ref('')
const question = ref('')
const settings = ref({ base_url: '', model: '', system_prompt: '', has_api_key: false })
const apiKey = ref('')
const clearKey = ref(false)
const origin = window.location.origin

async function connect() {
  busy.value = true
  error.value = ''
  try {
    settings.value = await getSettings(token.value.trim())
    token.value = token.value.trim()
    sessionStorage.setItem('admin-token', token.value)
    authenticated.value = true
  } catch (err) {
    sessionStorage.removeItem('admin-token')
    authenticated.value = false
    error.value = err.message
  } finally {
    busy.value = false
  }
}

function logout() {
  sessionStorage.removeItem('admin-token')
  token.value = ''
  apiKey.value = ''
  authenticated.value = false
  answer.value = ''
  notice.value = ''
}

async function save() {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const body = {
      base_url: settings.value.base_url,
      model: settings.value.model,
      system_prompt: settings.value.system_prompt
    }
    if (clearKey.value) body.api_key = ''
    else if (apiKey.value) body.api_key = apiKey.value
    settings.value = await saveSettings(token.value, body)
    apiKey.value = ''
    clearKey.value = false
    notice.value = '设置已保存，新请求立即生效。'
  } catch (err) {
    error.value = err.message
  } finally {
    busy.value = false
  }
}

async function submitQuestion() {
  asking.value = true
  error.value = ''
  answer.value = ''
  try {
    answer.value = (await ask(token.value, question.value)).answer
  } catch (err) {
    error.value = err.message
  } finally {
    asking.value = false
  }
}

onMounted(() => { if (token.value) connect() })
</script>

<template>
  <div class="shell">
    <header class="header">
      <a class="brand" href="/" aria-label="MCP 问答服务">
        <img :src="logo" alt="" width="42" height="42">
        <span><strong>MCP 问答服务</strong><small>mcp-llm-qa</small></span>
      </a>
      <div class="header__right"><span class="status"><i></i> 服务运行中</span><button v-if="authenticated" class="link" @click="logout">退出</button></div>
    </header>
    <main>
      <div class="intro">
        <p class="eyebrow">MODEL CONTEXT PROTOCOL</p>
        <h1>让你的客户端<br><em>接入大模型问答。</em></h1>
        <p>配置一个兼容 OpenAI 的模型服务，将问答能力提供给语音助手和其他 MCP 客户端。</p>
      </div>

      <div v-if="error" class="message message--error" role="alert">{{ error }}</div>
      <div v-if="notice" class="message message--success" role="status">{{ notice }}</div>

      <section v-if="!authenticated" class="panel login">
        <div class="section-title"><span class="number">01</span><div><h2>管理登录</h2><p>输入部署时生成的管理令牌。</p></div></div>
        <form @submit.prevent="connect">
          <label for="admin-token">管理令牌</label>
          <input id="admin-token" v-model="token" type="password" autocomplete="off" required placeholder="输入 admin-token">
          <p class="hint">令牌保存在服务的数据目录，仅当前浏览器标签页记住登录。</p>
          <button type="submit" :disabled="busy">{{ busy ? '连接中…' : '进入设置' }}</button>
        </form>
      </section>

      <div v-else class="workspace">
        <section class="panel settings">
          <div class="section-title"><span class="number">01</span><div><h2>模型连接</h2><p>保存后，新的问答请求立即使用这些设置。</p></div></div>
          <form @submit.prevent="save">
            <label for="base-url">基础地址</label>
            <input id="base-url" v-model="settings.base_url" type="url" required placeholder="https://example.com/v1">
            <p class="hint">填写兼容 Chat Completions 的基础地址，包含 <code>/v1</code>。</p>
            <label for="model">模型名称</label>
            <input id="model" v-model="settings.model" required placeholder="例如 qwen3.8-max">
            <label for="api-key">API Key <span class="optional">{{ settings.has_api_key ? '已保存' : '可选' }}</span></label>
            <input id="api-key" v-model="apiKey" type="password" autocomplete="new-password" :disabled="clearKey" :placeholder="settings.has_api_key ? '留空以保留已有密钥' : '输入模型服务的 API Key'">
            <label v-if="settings.has_api_key" class="check"><input v-model="clearKey" type="checkbox"> 保存时删除已有密钥</label>
            <label for="prompt">系统提示词 <span class="optional">可选</span></label>
            <textarea id="prompt" v-model="settings.system_prompt" rows="3" placeholder="例如：请使用简洁自然的中文回答。"></textarea>
            <button type="submit" :disabled="busy">{{ busy ? '保存中…' : '保存设置' }}</button>
          </form>
        </section>

        <div class="side">
          <section class="panel test">
            <div class="section-title"><span class="number">02</span><div><h2>试试问答</h2><p>使用已保存的模型设置发送一次请求。</p></div></div>
            <form @submit.prevent="submitQuestion">
              <label for="question">你的问题</label>
              <textarea id="question" v-model="question" rows="3" required placeholder="例如：什么是 MCP？"></textarea>
              <button type="submit" class="secondary" :disabled="asking">{{ asking ? '正在等待回答…' : '发送问题' }}</button>
            </form>
            <div v-if="answer" class="answer"><span>模型回答</span><p>{{ answer }}</p></div>
          </section>
          <section class="note">
            <h2>连接 MCP 客户端</h2>
            <p>将地址 <code>{{ origin }}/mcp</code> 和数据目录中的 <code>mcp-token</code> 配置到客户端。</p>
            <p>问题会发送至所配置的模型服务，可能产生费用。远程访问请使用 HTTPS 或 SSH 隧道。</p>
            <a href="https://github.com/LinuxSuRen/mcp-llm-qa" target="_blank" rel="noopener noreferrer">查看接入文档 ↗</a>
          </section>
        </div>
      </div>
    </main>
    <footer>为设备和应用提供简单的问答能力 <span>·</span> Apache-2.0</footer>
  </div>
</template>
