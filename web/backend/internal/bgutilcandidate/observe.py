"""Separate administrator-only observation entrypoint. No arguments accepted."""
import json
import os
import shutil
import signal
import sys

sys.path.insert(0, '/app/bgutil-candidate')
from runner import CACHE, ProviderFailure, interpreter_hosts, interpreter_observations, run_child


def main():
    signal.signal(signal.SIGTERM, lambda *_: (_ for _ in ()).throw(KeyboardInterrupt()))
    code = 1
    report = {'diagnostic_version': 4, 'operation': 'interpreter_host_observation', 'outcome': 'failed'}
    try:
        if len(sys.argv) != 1:
            raise ProviderFailure('arguments_invalid')
        interpreter_hosts.clear()
        interpreter_observations.clear()
        run_child(['/usr/bin/prlimit', '--fsize=1073741824', '--cpu=14400', '--nofile=128', '--',
                   '/usr/local/bin/node', '/app/bgutil/server/observe-host.mjs'], timeout=20)
        if len(interpreter_hosts) != 1 or len(interpreter_observations) != 1:
            raise ProviderFailure('observation_host_missing')
        observation = interpreter_observations[0]
        report.update(outcome='observed', interpreter_host=observation['host'],
                      **{key: observation[key] for key in ('path_class', 'grammar_id', 'query_present', 'fragment_present', 'prefix_family', 'path_shape')})
        os.umask(0o077)
        fd = os.open('/outputs/observation.json', os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'w') as output:
            output.write(json.dumps(report, separators=(',', ':')) + '\n')
        code = 0
    except BaseException:
        print('{"diagnostic_version":4,"operation":"interpreter_host_observation","outcome":"failed"}', file=sys.stderr)
    finally:
        shutil.rmtree(CACHE, ignore_errors=True)
    return code


if __name__ == '__main__':
    sys.exit(main())
