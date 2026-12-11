let ws = null;
let audioCtx = null;
let micStream = null;
let nextPlayTime = 0;

async function toggleVoice() {
  const btn = document.getElementById('micToggle');
  if (ws) {
    ws.close();
    ws = null;
    if (micStream) micStream.getTracks().forEach(t => t.stop());
    if (audioCtx) await audioCtx.close();
    document.body.dataset.signals = JSON.stringify({ micActive: false, statusText: 'Session ended' });
    return;
  }

  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  ws = new WebSocket(`${proto}//${location.host}/ws/live`);
  ws.binaryType = 'arraybuffer';

  ws.onopen = async () => {
    audioCtx = new AudioContext({ sampleRate: 16000 });
    await audioCtx.audioWorklet.addModule('/pcm-processor.js');
    micStream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, sampleRate: 16000 } });
    const src = audioCtx.createMediaStreamSource(micStream);
    const worklet = new AudioWorkletNode(audioCtx, 'pcm-processor');
    worklet.port.onmessage = (e) => {
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(e.data);
    };
    src.connect(worklet);
    nextPlayTime = audioCtx.currentTime;
  };

  ws.onmessage = async (event) => {
    if (typeof event.data === 'string') return;
    // Gemini Live returns 24kHz PCM16 mono audio
    const pcm16 = new Int16Array(event.data);
    const float32 = new Float32Array(pcm16.length);
    for (let i = 0; i < pcm16.length; i++) float32[i] = pcm16[i] / 32768.0;

    const playCtx = audioCtx || new AudioContext({ sampleRate: 24000 });
    const buf = playCtx.createBuffer(1, float32.length, 24000);
    buf.copyToChannel(float32, 0);
    const src = playCtx.createBufferSource();
    src.buffer = buf;
    src.connect(playCtx.destination);
    const startAt = Math.max(playCtx.currentTime, nextPlayTime);
    src.start(startAt);
    nextPlayTime = startAt + buf.duration;
  };
}

function sendText(el) {
  if (ws && ws.readyState === WebSocket.OPEN && el.value.trim()) {
    ws.send(JSON.stringify({ text: el.value.trim() }));
    el.value = '';
  }
}
