let ws = null;
let audioCtx = null;
let micStream = null;
let nextPlayTime = 0;

function clearTranscript() {
  const el = document.getElementById('transcript');
  if (!el) return;
  el.innerHTML = '';
  lastInterimEl = null;
}

async function toggleVoice() {
  const btn = document.getElementById('micToggle');
  if (ws) {
    ws.close();
    ws = null;
    if (micStream) micStream.getTracks().forEach(t => t.stop());
    if (audioCtx) await audioCtx.close();
    clearTranscript();
    btn.classList.remove('live');
    document.body.dataset.signals = JSON.stringify({ micActive: false, statusText: 'Session ended' });
    return;
  }

  ws = new WebSocket('ws/live');
  ws.binaryType = 'arraybuffer';

  ws.onopen = async () => {
    clearTranscript();
    btn.classList.add('live');
    document.body.dataset.signals = JSON.stringify({ micActive: true, statusText: 'Connecting…' });
    try {
      audioCtx = new AudioContext({ sampleRate: 16000 });
      await audioCtx.audioWorklet.addModule('pcm-processor.js');
      micStream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, sampleRate: 16000 } });
      const src = audioCtx.createMediaStreamSource(micStream);
      const worklet = new AudioWorkletNode(audioCtx, 'pcm-processor');
      worklet.port.onmessage = (e) => {
        if (ws && ws.readyState === WebSocket.OPEN) ws.send(e.data);
      };
      src.connect(worklet);
      nextPlayTime = audioCtx.currentTime;

      // Kick off the model greeting so the conversation starts without waiting for audio input.
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ text: 'Please introduce yourself.' }));
      }
    } catch (err) {
      console.error('mic/audio setup failed:', err);
      audioCtx = null;
      micStream = null;
      document.body.dataset.signals = JSON.stringify({ micActive: false, statusText: 'Text mode — mic unavailable' });
    }

    // Kick off the model greeting so the conversation starts without waiting for audio input.
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ text: 'Please introduce yourself.' }));
    }
  };

  ws.onclose = () => {
    btn.classList.remove('live');
    document.body.dataset.signals = JSON.stringify({ micActive: false, statusText: 'Ready to talk' });
    ws = null;
  };

  ws.onmessage = async (event) => {
    if (typeof event.data === 'string') {
      try {
        const msg = JSON.parse(event.data);
        if (msg.type === 'input_transcription' || msg.type === 'output_transcription') {
          renderTranscription(msg.type, msg.text, !!msg.interim);
        }
      } catch (e) {
        // ignore non-JSON text frames
      }
      return;
    }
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
  const text = el.value.trim();
  if (ws && ws.readyState === WebSocket.OPEN && text) {
    ws.send(JSON.stringify({ text }));
    el.value = '';
    renderTranscription('input_transcription', text, false);
  }
}

let lastInterimEl = null;

function renderTranscription(type, text, interim) {
  const el = document.getElementById('transcript');
  if (!el) return;

  const isInput = type === 'input_transcription';
  const who = isInput ? 'You' : 'TasteBud';
  const cls = isInput ? 'who-input' : 'who-model';

  if (interim && isInput) {
    if (lastInterimEl) {
      lastInterimEl.querySelector('.text').textContent = text;
    } else {
      const entry = document.createElement('div');
      entry.className = 'transcript-entry ' + cls + ' interim';
      entry.innerHTML = '<span class="who">' + who + '</span><span class="text">' + escapeHtml(text) + '</span>';
      el.appendChild(entry);
      lastInterimEl = entry;
    }
    el.scrollTop = el.scrollHeight;
    return;
  }

  // Final transcription: promote any pending interim entry to final, then append new entry
  if (lastInterimEl) {
    lastInterimEl.classList.remove('interim');
    lastInterimEl = null;
  }

  const entry = document.createElement('div');
  entry.className = 'transcript-entry ' + cls;
  entry.innerHTML = '<span class="who">' + who + '</span><span class="text">' + escapeHtml(text) + '</span>';
  el.appendChild(entry);
  el.scrollTop = el.scrollHeight;
}

function escapeHtml(s) {
  const d = document.createElement('div');
  d.textContent = s;
  return d.innerHTML;
}
