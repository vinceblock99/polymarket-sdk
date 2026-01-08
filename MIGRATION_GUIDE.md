# 迁移到新仓库指南

本指南将帮助你：
1. 重写 Git 历史，更新作者信息
2. 移除旧的 remote
3. 链接到新仓库 `github.com/polymarket/go-sdk`
4. 推送到新仓库

## 前置条件

1. 确保所有更改已提交或暂存
2. 在 GitHub 上创建新仓库：`github.com/polymarket/go-sdk`
3. 确保有新仓库的推送权限

## 方法 1：使用自动化脚本（推荐）

```bash
# 1. 运行迁移脚本
./migrate_to_new_repo.sh

# 2. 添加新仓库 remote
git remote add origin git@github.com:polymarket/go-sdk.git

# 3. 推送到新仓库
git push -u origin main

# 4. 如果需要推送所有分支和标签
git push -u origin --all
git push -u origin --tags
```

## 方法 2：手动执行步骤

### 步骤 1: 备份当前分支

```bash
git branch backup-$(date +%Y%m%d)
```

### 步骤 2: 重写 Git 历史

```bash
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
```

### 步骤 3: 清理备份

```bash
git for-each-ref --format="%(refname)" refs/original/ | xargs -n 1 git update-ref -d
git reflog expire --expire=now --all
git gc --prune=now --aggressive
```

### 步骤 4: 移除旧 remote

```bash
git remote remove origin
```

### 步骤 5: 添加新 remote

```bash
# 使用 SSH
git remote add origin git@github.com:polymarket/go-sdk.git

# 或使用 HTTPS
git remote add origin https://github.com/polymarket/go-sdk.git
```

### 步骤 6: 推送到新仓库

```bash
# 推送主分支
git push -u origin main

# 推送所有分支
git push -u origin --all

# 推送所有标签
git push -u origin --tags
```

## 验证

```bash
# 检查作者信息
git log --format="%aN <%aE>" | sort -u

# 检查 remote
git remote -v

# 检查提交历史
git log --oneline
```

## 注意事项

1. ⚠️ **重写历史会改变所有提交的 SHA**，这是正常的
2. ⚠️ **如果旧仓库还有人在使用，需要通知他们**
3. ✅ **新仓库是全新的，可以安全地 force push**
4. ✅ **备份分支已创建，可以随时恢复**

## 如果出现问题

```bash
# 恢复备份分支
git checkout backup-YYYYMMDD

# 或者重置到重写前的状态（如果备份还在）
git reset --hard refs/original/refs/heads/main
```

## 清理

迁移成功后，可以删除备份分支：

```bash
git branch -D backup-YYYYMMDD
```
