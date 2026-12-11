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

// DOM-only reset of profile cards + raw-json (no network, no Datastar patch).
// Called when WS/SSE may be tearing down (ws.onclose) and for immediate visual
// feedback while the SSE broadcast from /profile/reset is in flight.
function resetProfileCardsDOM() {
  const healthCard = document.getElementById('health-card');
  if (healthCard) {
    healthCard.innerHTML = '<h2>Health Baseline &amp; AI Guardrails</h2><p style="color: var(--text-2);">Share your date of birth and medical history by voice to generate guardrails.</p>';
  }
  const anchorsCard = document.getElementById('anchors-card');
  if (anchorsCard) {
    anchorsCard.innerHTML = '<h2>Confirmed Palate Anchors</h2><p style="color: var(--text-2);">Dishes selected during example-led turns will appear here.</p>';
  }
  const exceptionsCard = document.getElementById('exceptions-card');
  if (exceptionsCard) {
    exceptionsCard.innerHTML = '<h2>Scoped Exceptions</h2><p style="color: var(--text-2);">Personal habits preserved with safe pairing rules will appear here.</p>';
  }
  const rawJson = document.getElementById('raw-json');
  if (rawJson) {
    rawJson.textContent = '{}';
  }
}

// Reset the default profile via the backend (/profile/reset publishes the empty
// profile via SSE, which updates data-text="$rawJson" automatically) and reflect
// it in the DOM immediately. Call only while WS/SSE is still open.
function clearProfile() {
  fetch('/profile/reset', { method: 'POST' }).catch(() => {
    // Ignore network errors — DOM fallback below still resets the UI.
  });
  resetProfileCardsDOM();
}

async function toggleVoice() {
  const btn = document.getElementById('micToggle');
  if (ws) {
    clearTranscript();
    clearProfile();
    btn.classList.remove('live');
    document.body.dataset.signals = JSON.stringify({ micActive: false, statusText: 'Session ended' });
    ws.close();
    ws = null;
    if (micStream) micStream.getTracks().forEach(t => t.stop());
    if (audioCtx) await audioCtx.close();
    return;
  }

  ws = new WebSocket('ws/live');
  ws.binaryType = 'arraybuffer';

  ws.onopen = async () => {
    clearTranscript();
    clearProfile();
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
    // DOM-only reset — SSE/backend unreachable once WS is closed.
    resetProfileCardsDOM();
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
