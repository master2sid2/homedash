export default function create({ ctx, params, color }) {
  let w = 0, h = 0, time = 0;
  return {
    resize(nw, nh) { w = nw; h = nh; },
    frame(t, dt) {
      time += dt * params.speed / 40;
      ctx.clearRect(0, 0, w, h);
      for (let i = 0; i < 4; i++) {
        const top = h - h * params.height / 100 * (1 - i * 0.2), amp = 12 + i * 5 + h * 0.012;
        ctx.fillStyle = color(0.09 + i * 0.03);
        ctx.beginPath(); ctx.moveTo(0, h);
        for (let x = 0; x <= w + 12; x += 12) {
          ctx.lineTo(x, top + Math.sin(x * 0.004 * (1 + i * 0.25) + time * (0.6 + i * 0.22) + i * 1.7) * amp + Math.sin(x * 0.0017 - time * 0.4 + i) * amp);
        }
        ctx.lineTo(w, h); ctx.fill();
      }
    },
  };
}
