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
