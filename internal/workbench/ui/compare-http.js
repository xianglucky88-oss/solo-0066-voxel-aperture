import { get } from './http.js';

export { get };

// runCompare 调用矩形加权基准比对接口；业务错误（HTTP 4xx 且 ok=false）抛出中文消息。
export async function runCompare(input) {
  const response = await fetch('/api/compare/solve', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.ok === false) {
    throw new Error(data.error || `HTTP ${response.status}`);
  }
  return data;
}
