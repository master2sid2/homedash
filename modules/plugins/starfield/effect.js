export default function create({ ctx, params, color }) {
  let w = 0, h = 0;
  const star = (z) => ({ x: Math.random() * 2 - 1, y: Math.random() * 2 - 1, z });
  const stars = Array.from({ length: params.count }, () => star(Math.random()));
  return {
    resize(nw, nh) { w = nw; h = nh; },
    frame(t, dt) {
      ctx.clearRect(0, 0, w, h);
      const f = Math.max(w, h) * 0.5;
      ctx.lineCap = 'round';
      stars.forEach((s, i) => {
        const before = s.z;
        s.z -= dt * params.speed / 300;
        const x = w / 2 + s.x / s.z * f * 0.5, y = h / 2 + s.y / s.z * f * 0.5;
        if (s.z <= 0.02 || x < 0 || x > w || y < 0 || y > h) { stars[i] = star(0.5 + Math.random() * 0.5); return; }
        ctx.strokeStyle = color(Math.min(1, (1 - s.z) * 1.1));
        ctx.lineWidth = (1 - s.z) * 2 + 0.3;
        ctx.beginPath();
        ctx.moveTo(w / 2 + s.x / before * f * 0.5, h / 2 + s.y / before * f * 0.5);
        ctx.lineTo(x + 0.1, y); ctx.stroke();
      });
    },
  };
}
