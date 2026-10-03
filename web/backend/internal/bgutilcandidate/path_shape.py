"""Closed, aggregate-only observation schema; never accepts raw path fields."""
ENUMS = {
    'canonicality': {'canonical', 'too_long', 'non_ascii_or_space', 'encoded', 'backslash', 'query_or_fragment', 'authority_mismatch', 'repeated_slash', 'dot_segment'},
    'segment_count': {'unavailable', 'zero', 'one', 'two', 'three', 'four', 'five_or_more'},
    'variable_length': {'unavailable', 'empty', '1_64', '65_256', '257_1024', 'over_1024'},
    'variable_charset': {'unavailable', 'empty', 'allowed', 'disallowed'},
    'rejection_reason': {'none', 'noncanonical', 'anti_bot', 'prefix_mismatch', 'segment_count', 'suffix_mismatch', 'variable_empty', 'variable_too_long', 'variable_charset'},
}
BOOLS = {'authority_exact', 'prefix_expected', 'suffix_js'}


def valid_path_shape(value, path_class=None):
    valid = (isinstance(value, dict) and set(value) == set(ENUMS) | BOOLS
            and all(type(value[key]) is bool for key in BOOLS)
            and all(isinstance(value[key], str) and value[key] in choices for key, choices in ENUMS.items()))
    if not valid or path_class is None:
        return valid
    if path_class == 'interpreter_script_candidate':
        return (value['canonicality'] == 'canonical' and value['rejection_reason'] == 'none'
                and all(value[key] for key in BOOLS) and value['segment_count'] == 'three'
                and value['variable_length'] in {'1_64', '65_256'} and value['variable_charset'] == 'allowed')
    if path_class == 'anti_bot':
        return value['canonicality'] == 'canonical' and value['rejection_reason'] == 'anti_bot' and value['authority_exact']
    return path_class == 'other' and value['rejection_reason'] not in {'none', 'anti_bot'}


def valid_observation_shape(obj):
    """Validate v4 relationships without reconstructing or receiving a raw path."""
    shape = obj['path_shape']
    family = obj['prefix_family']
    if (not isinstance(family, str) or family not in {'google_js_bg', 'google_js_th', 'anti_bot', 'noncanonical', 'other'}
            or not valid_path_shape(shape, obj['path_class'])):
        return False
    canonical = shape['canonicality'] == 'canonical'
    if (family == 'noncanonical') == canonical:
        return False
    if shape['authority_exact'] and obj['host'] != 'www.google.com':
        return False
    if canonical and (not shape['authority_exact'] or obj['query_present'] or obj['fragment_present']):
        return False
    if shape['canonicality'] == 'query_or_fragment' and not (obj['query_present'] or obj['fragment_present']):
        return False
    if not shape['authority_exact'] and any((shape['prefix_expected'], shape['suffix_js'],
                                           shape['segment_count'] != 'unavailable', shape['variable_length'] != 'unavailable',
                                           shape['variable_charset'] != 'unavailable')):
        return False
    if (shape['variable_length'] == 'unavailable') != (shape['variable_charset'] == 'unavailable'):
        return False
    if (shape['variable_length'] == 'empty') != (shape['variable_charset'] == 'empty'):
        return False
    if canonical:
        if family == 'google_js_bg' and not shape['prefix_expected']:
            return False
        if family != 'google_js_bg' and shape['prefix_expected']:
            return False
        if family == 'google_js_th' and (obj['path_class'] != 'other' or shape['rejection_reason'] != 'prefix_mismatch'):
            return False
        if family == 'anti_bot' and obj['path_class'] != 'anti_bot':
            return False
        if family == 'other' and (obj['path_class'] != 'other' or shape['rejection_reason'] != 'prefix_mismatch'):
            return False
        if family in {'google_js_bg', 'google_js_th'}:
            if shape['segment_count'] not in {'two', 'three', 'four', 'five_or_more'}:
                return False
            single_final = shape['segment_count'] in {'two', 'three'}
            if single_final == (shape['variable_length'] == 'unavailable'):
                return False
            if shape['segment_count'] == 'two' and shape['variable_length'] != 'empty':
                return False
        elif shape['variable_length'] != 'unavailable':
            return False
    # Same priority as the raw observer, keeping the bg grammar unchanged.
    reason = 'noncanonical'
    if canonical:
        if family == 'anti_bot': reason = 'anti_bot'
        elif not shape['prefix_expected']: reason = 'prefix_mismatch'
        elif shape['segment_count'] != 'three': reason = 'segment_count'
        elif not shape['suffix_js']: reason = 'suffix_mismatch'
        elif shape['variable_length'] == 'empty': reason = 'variable_empty'
        elif shape['variable_length'] in {'257_1024', 'over_1024'}: reason = 'variable_too_long'
        elif shape['variable_charset'] != 'allowed': reason = 'variable_charset'
        else: reason = 'none'
    return shape['rejection_reason'] == reason
