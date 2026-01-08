#!/bin/bash

# 迁移到新仓库的脚本
# 用途：重写 Git 历史更新作者信息，并链接到新仓库

set -e  # 遇到错误立即退出

echo "=== 步骤 1: 备份当前分支 ==="
BACKUP_BRANCH="backup-$(date +%Y%m%d-%H%M%S)"
git branch "$BACKUP_BRANCH"
echo "✅ 已创建备份分支: $BACKUP_BRANCH"

echo ""
echo "=== 步骤 2: 重写 Git 历史，更新作者信息 ==="
echo "将把所有 'jerry <>' 的作者信息更新为 'aeternae <aeternae@pku.edu.cn>'"

git filter-branch --env-filter '
OLD_EMAIL=""
OLD_NAME="jerry"
CORRECT_NAME="aeternae"
CORRECT_EMAIL="aeternae@pku.edu.cn"

if [ "$GIT_COMMITTER_EMAIL" = "$OLD_EMAIL" ] || [ "$GIT_COMMITTER_NAME" = "$OLD_NAME" ]
then
    export GIT_COMMITTER_NAME="$CORRECT_NAME"
    export GIT_COMMITTER_EMAIL="$CORRECT_EMAIL"
fi
if [ "$GIT_AUTHOR_EMAIL" = "$OLD_EMAIL" ] || [ "$GIT_AUTHOR_NAME" = "$OLD_NAME" ]
then
    export GIT_AUTHOR_NAME="$CORRECT_NAME"
    export GIT_AUTHOR_EMAIL="$CORRECT_EMAIL"
fi
' --tag-name-filter cat -- --branches --tags

echo "✅ Git 历史已重写"

echo ""
echo "=== 步骤 3: 清理 filter-branch 备份 ==="
git for-each-ref --format="%(refname)" refs/original/ | xargs -n 1 git update-ref -d
git reflog expire --expire=now --all
git gc --prune=now --aggressive

echo "✅ 清理完成"

echo ""
echo "=== 步骤 4: 移除旧的 remote ==="
git remote remove origin
echo "✅ 已移除旧 remote"

echo ""
echo "=== 步骤 5: 添加新的 remote ==="
echo "请手动执行以下命令添加新仓库："
echo ""
echo "  git remote add origin git@github.com:polymarket/go-sdk.git"
echo ""
echo "或者使用 HTTPS："
echo ""
echo "  git remote add origin https://github.com/polymarket/go-sdk.git"
echo ""

echo "=== 完成！ ==="
echo ""
echo "下一步操作："
echo "1. 在 GitHub 上创建新仓库: github.com/polymarket/go-sdk"
echo "2. 执行: git remote add origin <新仓库URL>"
echo "3. 执行: git push -u origin main"
echo "4. 如果需要推送所有分支和标签: git push -u origin --all && git push -u origin --tags"
echo ""
echo "验证作者信息:"
echo "  git log --format='%aN <%aE>' | sort -u"
