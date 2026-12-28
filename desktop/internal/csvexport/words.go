package csvexport

import "ohmytai/desktop/internal/lang"

// The words of a CSV file: the headings and the category of what is in none.
// They follow the language in force, as the file is for reading in a
// spreadsheet and is never read back.
var (
	none = lang.T("未分类", "Uncategorized")

	headDate     = lang.T("日期", "Date")
	headStart    = lang.T("开始", "Start")
	headEnd      = lang.T("结束", "End")
	headApp      = lang.T("应用", "App")
	headCategory = lang.T("分类", "Category")
	headSeconds  = lang.T("秒", "Seconds")
	headZone     = lang.T("时区", "Time zone")
	headSite     = lang.T("网站", "Website")
)
