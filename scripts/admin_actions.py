"""Drive the real administration forms from validation scripts (ISSUE-332)."""
import html
import re
import urllib.parse


def profile(server, slug):
    """Resolve public metadata without using a removed management endpoint."""
    return server.request('GET', '/apis/tunetrail/v1/profiles/' + slug)


def action(server, page, path, values=None, expected=303, headers=None):
    """Fetch current CSRF and submission tokens before submitting an HTML action."""
    from validate_admin_webui import Forms, csrf
    forms = Forms(server)
    body, _ = forms.request('GET', page)
    fields = dict(values or {}, csrf_token=csrf(body))
    ticket = re.search(rb'name="submission_token" value="([^"]+)"', body)
    if ticket:
        fields['submission_token'] = ticket[1].decode()
    return forms.request('POST', path, fields, expected=expected, headers=headers)


def create_profile(server, values, expected=303):
    """Create through /admin and read the resulting public profile."""
    action(server, '/admin', '/admin/profile/create', values, expected)
    if expected == 303:
        return profile(server, values['slug'])


def save_profile(server, slug, values, expected=303, headers=None):
    """Preserve omitted identity fields when saving the administration form."""
    p = profile(server, slug)
    fields = dict(display_name=p['display_name'], slug=p['slug'], profile_slug=p['slug'])
    fields.update(values)
    action(server, '/account' if p['id'] == 1 else f'/admin?profile={p["id"]}', f'/admin/profile/{p["id"]}/save', fields, expected, headers)
    if expected == 303:
        return profile(server, fields['slug'])


def keys(server, slug):
    """Read key values and IDs from the authenticated keys tab, checking their pairing."""
    from validate_admin_webui import Forms
    p = profile(server, slug)
    body, _ = Forms(server).request('GET', f'/admin?section=keys&profile={p["id"]}', expected=303 if p['id'] == 1 else 200)
    # Own-profile tabs have a canonical /account URL.
    if p['id'] == 1:
        body, _ = Forms(server).request('GET', '/account/keys')
    values = re.findall(rb'<code class="account-key-value">([^<]+)</code>', body)
    ids = re.findall(rb'/keys/(\d+)/revoke"', body)
    assert len(values) == len(ids), 'key values and revocation forms differ'
    return [dict(id=int(i), key=html.unescape(v.decode()), profile_id=p['id']) for v, i in zip(values, ids)]


def create_key(server, slug, label):
    """Create a player key through its form and verify it appears in that profile."""
    p = profile(server, slug)
    before = {k['id'] for k in keys(server, slug)}
    action(server, '/admin', f'/admin/profile/{p["id"]}/keys/create', dict(profile_slug=slug, label=label))
    added = [k for k in keys(server, slug) if k['id'] not in before]
    assert len(added) == 1
    return added[0]


def revoke_key(server, slug, key_id, expected=303):
    """Revoke only the key addressed by the selected profile."""
    p = profile(server, slug)
    return action(server, '/admin', f'/admin/profile/{p["id"]}/keys/{key_id}/revoke', dict(profile_slug=slug, confirm='1'), expected)


def delete_profile(server, slug, values, expected=303):
    """Submit the reviewed profile deletion with its current plan and confirmation."""
    from validate_admin_webui import Forms
    p = profile(server, slug)
    base = f'/admin/profile/{p["id"]}'
    body, _ = Forms(server).request('GET', base + '/delete-review')
    form = re.search((r'(?s)<form[^>]+action="'+re.escape(base+'/delete')+r'"[^>]*>(.*?)</form>').encode(),body)
    assert form, 'missing profile deletion form'
    fields = {k.decode(): html.unescape(v.decode()) for k,v in re.findall(rb'<input[^>]+name="([^"]+)"[^>]+value="([^"]*)"', form[1])}
    fields.update(values, profile_slug=slug, confirm='1')
    return Forms(server).request('POST', base+'/delete', fields, expected=expected)


def upload(server, slug, format_name, data):
    """Upload through the same confirmed import form used by the browser."""
    from validate_admin_webui import Forms, csrf, multipart
    p = profile(server, slug)
    f = Forms(server)
    fields = dict(csrf_token=f.token(), submission_token=f.ticket(), profile_slug=slug,
                  profile_name=p['display_name'], confirm='1', format=format_name)
    body, content_type = multipart(fields, data)
    return f.request('POST', f'/admin/profile/{p["id"]}/import', body, expected=303, headers={'Content-Type':content_type})


def media(server, slug, kind, item_id, operation, values=None, expected=303, headers=None):
    """Submit a catalog or personal-history form with its selected profile context."""
    p = profile(server, slug)
    base = f'/{slug}/manage/{kind}/{item_id}'
    task = 'add-listen' if operation == 'listen-add' else 'edit'
    if operation == 'listen-delete':
        task = 'listen?listen_at=' + str(values['unix'])
        if values.get('event_id'):
            task += '&event_id=' + urllib.parse.quote(values['event_id'])
    fields = dict(profile_id=p['id'], profile_slug=slug, **(values or {}))
    return action(server, base+'/'+task, base+'/'+operation, fields, expected, headers)


def catalog_confirm(server, slug, kind, item_id, operation, to=None):
    """Review and confirm destructive catalog operations instead of bypassing their plan."""
    from validate_admin_webui import Forms, csrf
    p = profile(server, slug)
    base = f'/{slug}/manage/{kind}/{item_id}'
    page = base + '/review?action=' + operation
    if to is not None:
        page += '&to=' + str(to)
    body, _ = Forms(server).request('GET', page)
    plan = re.search(rb'name="plan" value="([^"]+)"', body)[1].decode()
    fields = dict(csrf_token=csrf(body), profile_id=p['id'],profile_slug=slug,plan=plan,confirm='1')
    ticket = re.search(rb'name="submission_token" value="([^"]+)"',body)
    if ticket:
        fields['submission_token'] = ticket[1].decode()
    return Forms(server).request('POST',base+'/confirm',fields,expected=303)


def relay_page(server, slug):
    """Resolve the canonical relay card for the authenticated administrator."""
    p = profile(server, slug)
    return '/account/relay' if p['id'] == 1 else f'/admin?section=relay&profile={p["id"]}'


def relay(server, slug, operation, values=None, expected=303, headers=None):
    """Use fresh CSRF and submission tokens for each real relay button."""
    p = profile(server, slug)
    fields = dict(profile_slug=slug, **(values or {}))
    return action(server, relay_page(server, slug), f'/admin/profile/{p["id"]}/relay/{operation}', fields, expected, headers)
