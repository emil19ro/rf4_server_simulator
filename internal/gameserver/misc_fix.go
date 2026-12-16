package gameserver

// 补充基础注册之外的一组协议命令：物品状态位与格位、玩家档案、公聊和容器枚举。
//
// 这些处理器通过 init 和 RegisterExtra 注册。扩展注册先执行，内建注册随后覆盖
// 相同命令，因此这里只负责补齐缺失的处理。

func init() {
	RegisterExtra(func(d *Dispatch) {
		d.Register(4, 9, hItemSetFlag)
		d.Register(4, 10, hItemSetSlot)
		d.Register(3, 20, hChangeName)
		d.Register(3, 21, hChangeRegion)
		d.Register(3, 23, hVerifyEmail)
		d.Register(24, 10, hSocialPublic)
		d.Register(24, 1, hSocialMove)
		d.Register(24, 2, hSocialCurrent)
		d.Register(24, 3, hSocialCurrent)
	})
}
