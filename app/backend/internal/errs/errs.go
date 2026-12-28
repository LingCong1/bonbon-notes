// Package errs 是错误码的唯一出处；码只在这里赋值，文案只在前端。
package errs

type Code int

const (
	NoteNotFound Code = 1001
	TitleEmpty   Code = 1002
	TitleTooLong Code = 1003
	MetaInvalid  Code = 1004
	NameTaken    Code = 1005
	UnsafeItem   Code = 1006
	// UnsafeReference 表示笔记里的相对资源引用无法安全解析或重定位，或外部笔记引用了要移动/重命名的目录内资源；detail 是相关笔记的库根相对路径。
	UnsafeReference Code = 1007

	StoreNotWritable     Code = 2001
	WriteFailed          Code = 2002
	ReadFailed           Code = 2003
	ExternallyChanged    Code = 2004
	DiskFull             Code = 2005
	NoteCorrupted        Code = 2006
	TxnFailed            Code = 2007
	RollbackFailed       Code = 2008
	RecoveredFromJournal Code = 2009

	ImageUnsupported  Code = 3001
	ImageTooLarge     Code = 3002 // v1 不产生：图片不设大小上限；码位保留，别复用
	ImageDecodeFailed Code = 3003
	CoverMissing      Code = 3004

	ConfigCorrupted  Code = 4001
	BootFailed       Code = 4002
	RootNotWritable  Code = 4003
	SettingsInvalid  Code = 4004
	ProjectsRead     Code = 4005
	ProjectChanged   Code = 4006
	ProjectDuplicate Code = 4007
	ProjectsWrite    Code = 4008

	DialogFailed        Code = 5001
	PlatformFailed      Code = 5002
	LinkOpenFailed      Code = 5003
	DownloadFailed      Code = 5004
	InstallerOpenFailed Code = 5005

	AIConfigInvalid   Code = 6001
	AIConfigRead      Code = 6002
	AIConfigChanged   Code = 6003
	AIConfigWrite     Code = 6004
	AISecretStore     Code = 6005
	AIKeyRejected     Code = 6006
	AIRequestRejected Code = 6007
	AIRateLimited     Code = 6008
	AIServiceFailed   Code = 6009
	AINetworkFailed   Code = 6010
	AIKeyRequired     Code = 6011

	CompletionFailed Code = 6101
	CompletionData   Code = 6102

	CodeGeneric Code = 9000
)
