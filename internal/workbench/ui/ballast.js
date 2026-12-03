// Seeds candidate pockets and counterweights for a request that does not
// carry them yet. Slots land on solid voxels spread across the grid; the
// weights are fine-grained enough to hit the buoyancy deficit closely.
export function seedBallast(request) {
  const size = request.size;
  if (!Array.isArray(size) || size.length !== 3) return null;
  const [nx, ny, nz] = size;
  const data = decode(request.voxels);
  if (!data || data.length !== nx * ny * nz) return null;
  const waterline = request.ballast?.waterline ?? 0.6;
  const cellVolume = 1 / (nx * ny * nz);
  const solid = [];
  let displaced = 0;
  let material = 0;
  for (let z = 0; z < nz; z++) {
    for (let y = 0; y < ny; y++) {
      for (let x = 0; x < nx; x++) {
        const byte = data[(z * ny + y) * nx + x];
        if (!byte) continue;
        solid.push([x, y, z]);
        material += cellVolume * byte / 255;
        if ((z + 0.5) / nz <= waterline) displaced += cellVolume;
      }
    }
  }
  if (solid.length < 3 || displaced <= material) return null;
  const count = Math.min(10, solid.length);
  const slots = [];
  for (let i = 0; i < count; i++) {
    const index = Math.min(solid.length - 1, Math.floor((i + 0.5) * solid.length / count));
    const [x, y, z] = solid[index];
    slots.push({
      x: round((x + 0.5) / nx),
      y: round((y + 0.5) / ny),
      z: round((z + 0.5) / nz)
    });
  }
  // Subset sums of k*unit (k=1..10) cover every multiple of unit, so a
  // thirtyfold grain keeps the rounding error well inside a typical tolerance.
  const need = displaced - material;
  const unit = need / 30;
  const weights = [];
  for (let i = 1; i <= 10; i++) weights.push({
    mass: round(unit * i)
  });
  return {
    slots,
    weights
  };
}
function decode(base64) {
  if (typeof base64 !== 'string') return null;
  try {
    const binary = atob(base64);
    const out = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
    return out;
  } catch {
    return null;
  }
}
function round(value) {
  return Math.round(value * 1e6) / 1e6;
}
