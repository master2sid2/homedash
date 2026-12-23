export default function create({ ctx, params, color, pointer }) {
  let w = 0, h = 0, dots = [];
  const link = params.link;
  return {
    resize(nw, nh) {
      w = nw; h = nh;
      const n = Math.round(params.count * Math.min(2.5, (w * h) / 1.4e6));
      dots = Array.from({ length: n }, () => {
        const a = Math.random() * 6.283, v = 0.3 + Math.random() * 0.7;
        return { x: Math.random() * w, y: Math.random() * h, vx: Math.cos(a) * v, vy: Math.sin(a) * v, r: 0.8 + Math.random() * 1.6 };
      });
    },
    frame(t, dt) {
      ctx.clearRect(0, 0, w, h);
      const k = dt * params.speed * 0.9;
      for (const d of dots) {
        d.x = (d.x + d.vx * k + w) % w; d.y = (d.y + d.vy * k + h) % h;
      }
      ctx.lineWidth = 1;
      for (let i = 0; i < dots.length; i++) {
        const a = dots[i];
        for (let j = i + 1; j < dots.length; j++) {
          const b = dots[j], dx = a.x - b.x, dy = a.y - b.y, q = dx * dx + dy * dy;
          if (q < link * link) {
            ctx.strokeStyle = color(0.32 * (1 - Math.sqrt(q) / link));
            ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y); ctx.stroke();
          }
        }
        const p = Math.hypot(a.x - pointer.x, a.y - pointer.y);
        if (p < link * 1.4) {
          ctx.strokeStyle = color(0.5 * (1 - p / (link * 1.4)));
          ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(pointer.x, pointer.y); ctx.stroke();
        }
        ctx.fillStyle = color(0.75);
        ctx.beginPath(); ctx.arc(a.x, a.y, a.r, 0, 6.283); ctx.fill();
      }
    },
  };
}
