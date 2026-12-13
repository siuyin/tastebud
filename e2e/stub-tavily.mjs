// Deterministic Tavily stub for E2E tests.
// POST /search returns canned JSON in the shape internal/tools expects
// (answer + results[].title/url/content/score). GET / is a readiness probe.
import { createServer } from 'node:http';

const port = Number(process.env.STUB_TAVILY_PORT || '18099');

const PAYLOAD = {
  answer:
    'Steamed fish is rich in lean protein and omega-3 fatty acids, and is gentle on digestion.',
  results: [
    {
      title: 'Stub Lamb Biriyani',
      url: 'https://example.com/stub-lamb-biriyani',
      content: 'A fragrant stub lamb biriyani with saffron and fried onions.',
      score: 0.95,
    },
    {
      title: 'Stub Chicken Biriyani Hybrid',
      url: 'https://example.com/stub-chicken-biriyani',
      content: 'A lighter stub chicken biriyani hybrid with cauliflower rice.',
      score: 0.85,
    },
    {
      title: 'Stub Vegetable Biriyani',
      url: 'https://example.com/stub-vegetable-biriyani',
      content: 'A stub vegetable biriyani with mixed vegetables and mild spices.',
      score: 0.75,
    },
  ],
};

const server = createServer((req, res) => {
  if (req.method === 'GET' && req.url === '/') {
    res.writeHead(200, { 'Content-Type': 'text/plain' });
    res.end('ok');
    return;
  }

  if (req.method === 'POST' && req.url === '/search') {
    req.resume();
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(PAYLOAD));
    return;
  }

  res.writeHead(404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify({ error: 'not found' }));
});

server.listen(port, '127.0.0.1', () => {
  console.log(`tavily stub listening on ${port}`);
});
