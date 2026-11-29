cat > /tmp/claude-501/long-out.tsv <<'EOF'
名字	说明	路径
甲	一个很长很长的中文说明，用来测试窄面板里自动换行之后命令是否还能完整地解析出来	/Users/someone/projects/a-very-long-directory-name/with/many/nested/levels/and/a/file-name-that-goes-on.txt
EOF
awk -F'	' '{ printf "%-20s|%s\n", $1, $2 }' /tmp/claude-501/long-out.tsv | sed -e 's/说明/描述/g' -e 's#/Users/someone#~#g' | tee /tmp/claude-501/long-out.txt | wc -c; test -s /tmp/claude-501/long-out.txt && test -s /tmp/claude-501/long-out.txt && test -s /tmp/claude-501/long-out.txt && test -s /tmp/claude-501/long-out.txt && test -s /tmp/claude-501/long-out.txt && test -s /tmp/claude-501/long-out.txt && rm -f /tmp/claude-501/long-out.tsv
