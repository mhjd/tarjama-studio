// Candidate-only client. The administrator's fetcher enforces network authority.
const http = require('node:http');
const { TextDecoder } = require('node:util');
const { interpreterPathClass, prefixFamily } = require('./interpreter-host.cjs');
const LIMIT = 2097152;
const DEADLINE_MS = 12000;
const ERRORS = new Set(['denied', 'invalid_request', 'busy', 'quota', 'timeout', 'dns_failed', 'dns_denied',
    'invalid_response', 'warp_failed', 'upstream_status', 'mime_denied', 'encoding_denied', 'framing_denied',
    'too_large', 'tls_failed', 'transport_failed', 'request_denied', 'channel_unavailable']);
function validUrl(value) {
    if (typeof value !== 'string' || prefixFamily(value) !== 'google_js_th') return false;
    const flags = interpreterPathClass(value);
    return !flags.query_present && !flags.fragment_present &&
        /^https:\/\/www\.google\.com\/js\/th\/[A-Za-z0-9_-]{1,256}\.js$/.test(value);
}
function fetchInterpreter(value, transport = http.request, timeoutMs = DEADLINE_MS) {
    return new Promise((resolve, reject) => {
        let done = false, req, timer;
        function finish(category, text) {
            if (done) return;
            done = true;
            clearTimeout(timer);
            if (req) req.destroy();
            process.stderr.write('TARJAMA_INTERPRETER_FETCH=' + JSON.stringify({
                outcome: category === 'success' ? 'success' : 'failed', category,
            }) + '\n');
            if (category === 'success') resolve(text);
            else reject(new Error('interpreter_' + category));
        }
        if (!validUrl(value)) { finish('denied'); return; }
        const body = Buffer.from(JSON.stringify({url: value}), 'utf8');
        if (body.length > 8192) { finish('invalid_request'); return; }
        // Fixed direct loopback destination; http.request ignores proxy environment.
        timer = setTimeout(() => finish('client_timeout'), timeoutMs);
        try {
            req = transport({hostname: '127.0.0.1', port: 18080, path: '/interpreter', method: 'POST',
                agent: false, maxHeaderSize: 8192,
                headers: {'Host': '127.0.0.1:18080', 'Content-Type': 'application/json',
                    'Content-Length': body.length, 'Connection': 'close'}}, response => {
                if (done) { response.destroy(); return; }
                const seen = new Set();
                for (let i = 0; i < response.rawHeaders.length; i += 2) {
                    const key = response.rawHeaders[i].toLowerCase();
                    if (seen.has(key)) { finish('invalid_response'); response.destroy(); return; }
                    seen.add(key);
                }
                const length = response.headers['content-length'];
                if (!/^(0|[1-9][0-9]{0,9})$/.test(length || '') || response.headers['transfer-encoding'] ||
                    (response.headers['content-encoding'] && response.headers['content-encoding'] !== 'identity')) {
                    finish('invalid_response'); response.destroy(); return;
                }
                const size = Number(length);
                const success = response.statusCode === 200;
                const cap = success ? LIMIT : 1024;
                if (size > cap) { finish('too_large'); response.destroy(); return; }
                if (success && response.headers['content-type'] !== 'application/javascript') {
                    finish('mime_denied'); response.destroy(); return;
                }
                if (!success && (![400, 403, 502].includes(response.statusCode) || response.headers['content-type'] !== 'application/json')) {
                    finish('invalid_response'); response.destroy(); return;
                }
                const chunks = []; let bytes = 0;
                response.on('data', chunk => {
                    if (done) return;
                    bytes += chunk.length;
                    if (bytes > cap || bytes > size) { finish('too_large'); response.destroy(); return; }
                    chunks.push(chunk);
                });
                response.on('error', () => finish('transport_failed'));
                response.on('aborted', () => finish('transport_failed'));
                response.on('end', () => {
                    if (done) return;
                    if (bytes !== size || !bytes) { finish('invalid_response'); return; }
                    let text;
                    try { text = new TextDecoder('utf-8', {fatal: true}).decode(Buffer.concat(chunks)); }
                    catch { finish('invalid_response'); return; }
                    if (success) { finish('success', text); return; }
                    // Closed single-field JSON grammar also rejects duplicate keys.
                    const match = /^\s*\{\s*"error"\s*:\s*"([a-z_]+)"\s*\}\s*$/.exec(text);
                    const expectedStatus = match && match[1] === 'channel_unavailable' ? 502 : match && match[1] === 'invalid_request' && response.statusCode === 400 ? 400 : 403;
                    const category = match && ERRORS.has(match[1]) && response.statusCode === expectedStatus ? match[1] : 'invalid_response';
                    finish(category);
                });
            });
            req.on('error', () => finish('transport_failed'));
            req.end(body);
        } catch { finish('transport_failed'); }
    });
}
module.exports = {fetchInterpreter, validUrl, LIMIT, DEADLINE_MS};
