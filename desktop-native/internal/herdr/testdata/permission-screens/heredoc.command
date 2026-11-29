python3 - <<'EOF'
import re
p = "internal/gui/assets/app.js"
s = open(p).read()
def sub(a, b):
    global s
    s = s.replace(a, b, 1)
sub('''  if (loads[k] == null && at > k.indexOf("/") + 1) k = k.slice(0, at);
  return [loads[k], loads["@each"]?.[k]];
}
''','''  if (loads[k] == null && at > k.indexOf("/") + 1) k = k.slice(0, at);
  return [loads[k], loads["@each"]?.[k]];
}
// tagFor: ref's tag as its plugin gave it since it listed it ("@tags",
// magpie.tag; "" for none), a model@size's its model's, else listed's
function tagFor(ref, listed) {
  const tags = modelLoads["@tags"] || {}, k = (ref || "").toLowerCase(), at = k.lastIndexOf("@");
  return tags[k] ?? (at > k.indexOf("/") + 1 ? tags[k.slice(0, at)] : null) ?? listed;
}
''')
# picker
sub('''    if (pick.modelPicker && o.tag) words.append(modelTag(o.tag));''','''    const mt = pick.modelPicker && modelTag(tagFor(o.ref, o.tag));
    if (mt) words.append(mt);''')
# editor chips
sub('''      if (m.tag) c.append(modelTag(m.tag));''','''      const mt = modelTag(tagFor(p.id + "/" + m.id, m.tag));
      if (mt) c.append(mt);''')
open(p,"w").write(s)
EOF
grep -n "^  const draw = () => {" internal/gui/assets/app.js | awk -F: '$1>11700'
