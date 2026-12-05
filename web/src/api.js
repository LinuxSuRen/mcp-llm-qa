async function request(path, { token, method = 'GET', body, timeout = 15000 }) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeout)
  try {
    const response = await fetch(path, {
      method,
      headers: { Authorization: `Bearer ${token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body ? JSON.stringify(body) : undefined,
      signal: controller.signal
    })
    const payload = await response.json().catch(() => null)
    if (!response.ok) throw new Error(payload?.error?.message || `请求失败（HTTP ${response.status}）`)
    return payload.data
  } catch (error) {
    if (error.name === 'AbortError') throw new Error('请求超时，请稍后重试')
    if (error instanceof TypeError) throw new Error('无法连接服务，请确认服务已启动')
    throw error
  } finally {
    clearTimeout(timer)
  }
}

export const getSettings = token => request('/api/settings', { token })
export const saveSettings = (token, body) => request('/api/settings', { token, method: 'PUT', body })
export const ask = (token, question) => request('/api/chat', { token, method: 'POST', body: { question }, timeout: 29000 })
