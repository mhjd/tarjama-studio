"""Script-only adapter of the pinned BgUtils 2.0.0 provider base."""
from yt_dlp.extractor.youtube.pot.provider import (
    PoTokenResponse, register_preference, register_provider,
)
from yt_dlp.extractor.youtube.pot.utils import get_webpo_content_binding
from yt_dlp_plugins.extractor.getpot_bgutil import BgUtilPTPBase
from runner import ProviderFailure, SCRIPT, generate, run_child

state = {"provider_available": False, "provider_invoked": False,
         "token_nonempty": False, "token_supplied": False}


@register_provider
class TarjamaBgUtilScriptPTP(BgUtilPTPBase):
    PROVIDER_NAME = "bgutil:script-node"

    def is_available(self):
        try:
            version = run_child(["/usr/local/bin/node", SCRIPT, "--version"], timeout=15)
            available = version.strip() == b"2.0.0"
        except ProviderFailure:
            available = False
        state["provider_available"] = available
        return available

    def _real_request_pot(self, request):
        state["provider_invoked"] = True
        # Only one external provider exists; the wrapper refuses missing tokens
        # even if yt-dlp's director catches this exception and returns None.
        token = generate(request, get_webpo_content_binding(request)[0])
        state["token_nonempty"] = bool(token)
        return PoTokenResponse(po_token=token)


@register_preference(TarjamaBgUtilScriptPTP)
def preference(provider, request):
    return 10


__all__ = ["TarjamaBgUtilScriptPTP"]
