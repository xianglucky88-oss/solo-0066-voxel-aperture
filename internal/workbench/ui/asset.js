export function bindAsset(target, read, set, process, report) {
  const input = target.querySelector('input');
  input.addEventListener('change', async () => {
    const file = input.files[0];
    if (!file) return;
    try {
      const request = read();
      if (!Array.isArray(request.size) || request.size.length !== 3 || request.size.some(n => !Number.isInteger(n) || n < 2 || n > 80)) throw new Error('请先在 JSON 中设置三个体素维度，各为 2–80');
      if (request.size.reduce((area, n) => area * n, 1) !== file.size) throw new Error('RAW 字节数与体素尺寸不一致');
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = '';
      for (let i = 0; i < bytes.length; i += 8192) binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
      const updated = {
        ...request,
        voxels: btoa(binary)
      };
      set(updated);
      await process(updated);
    } catch (error) {
      report(error);
    } finally {
      input.value = '';
    }
  });
}
