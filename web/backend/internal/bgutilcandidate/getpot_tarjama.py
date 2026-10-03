"""Script-only adapter of the pinned BgUtils 2.0.0 provider base."""
from yt_dlp.extractor.youtube.pot.provider import (
    PoTokenResponse, register_preference, register_provider,
)
from yt_dlp.extractor.youtube.pot.utils import get_webpo_content_binding
from yt_dlp_plugins.extractor.getpot_bgutil import BgUtilPTPBase
from runner import ProviderFailure, SCRIPT, generate, run_child
import download_diagnostics as diagnostics

state = {"provider_availability_checked": False, "provider_available": False, "provider_invoked": False,
         "token_nonempty": False, "token_supplied": False}


@register_provider
class TarjamaBgUtilScriptPTP(BgUtilPTPBase):
    PROVIDER_NAME = "bgutil:script-node"

    def is_available(self):
        previous = diagnostics.enter('provider_availability')
        state['provider_availability_checked'] = True
        try:
            version = run_child(["/usr/local/bin/node", SCRIPT, "--version"], timeout=15)
            available = version.strip() == b"2.0.0"
            if not available:
                diagnostics.note('provider_version_mismatch')
        except ProviderFailure as error:
            available = False
            diagnostics.note(error.args[0] if error.args and error.args[0] in {
                'provider_start_failed', 'provider_timeout', 'provider_output_limit', 'provider_failed', 'cache_invalid'
            } else 'provider_failed')
        state["provider_available"] = available
        diagnostics.enter(previous)
        return available

    def _real_request_pot(self, request):
        previous = diagnostics.enter('provider_invocation')
        state["provider_invoked"] = True
        try:
            token = generate(request, get_webpo_content_binding(request)[0])
            state["token_nonempty"] = bool(token)
            return PoTokenResponse(po_token=token)
        except ProviderFailure as error:
            diagnostics.note(error.args[0] if error.args and error.args[0] in {
                'provider_start_failed', 'provider_timeout', 'provider_output_limit', 'provider_failed',
                'cache_invalid', 'proxy_invalid', 'transport_invalid', 'provider_context_invalid',
                'binding_missing', 'provider_input_limit', 'provider_invalid_response'
            } else 'provider_failed')
            raise
        except Exception as error:
            diagnostics.capture(error)
            raise
        finally:
            diagnostics.enter(previous)


@register_preference(TarjamaBgUtilScriptPTP)
def preference(provider, request):
    return 10


__all__ = ["TarjamaBgUtilScriptPTP"]
