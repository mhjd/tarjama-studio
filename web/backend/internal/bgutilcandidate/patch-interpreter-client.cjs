// Applied only to the separate client image, after the observation patch.
const fs = require('node:fs');
const file = '/app/server/src/session_manager.ts';
const source = fs.readFileSync(file, 'utf8');
const needle = '            const interpreterJSResponse = await potCtx.fetch(\n' +
    '                `https:${privateDoNotAccessOrElseTrustedResourceUrlWrappedValue}`,\n' +
    '            );\n' +
    '            const interpreterJS = await interpreterJSResponse.text();';
if (source.split(needle).length !== 2) throw new Error('Pinned interpreter fetch mismatch');
const replacement = '            const interpreterJS = await tarjamaRequire("../interpreter-client.cjs").fetchInterpreter(\n' +
    '                `https:${privateDoNotAccessOrElseTrustedResourceUrlWrappedValue}`,\n' +
    '            );';
fs.writeFileSync(file, source.replace(needle, replacement));
