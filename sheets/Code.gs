/** @OnlyCurrentDoc */
function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('Подключиться', 'connect')
    .addItem('Отправить строку', 'sendRow')
    .addItem('Обновить отчёт', 'refreshReport')
    .addSeparator()
    .addItem('Включить отправку по слову «Отправить»', 'enableEditTrigger')
    .addItem('Выйти', 'disconnect')
    .addToUi();
}

function connect() {
  const html = HtmlService.createHtmlOutput(`
    <form id="form" style="font:14px Arial;line-height:1.8" onsubmit="return submitForm(event)">
      <label>Публичный HTTPS-адрес Gateway<br><input type="url" name="origin" placeholder="https://finance.example.org" required size="42"></label><br>
      <label>Email<br><input type="email" name="email" autocomplete="username" required size="42"></label><br>
      <label>Пароль<br><input type="password" name="password" required size="42"></label><br>
      <label><input type="checkbox" name="register"> Зарегистрировать новый аккаунт</label><br>
      <button>Подключиться</button> <span id="result" role="status"></span>
    </form>
    <script>
      function submitForm(e) {
        e.preventDefault();
        const f = e.target, button = f.querySelector('button');
        button.disabled = true;
        document.getElementById('result').textContent = 'Соединение…';
        google.script.run.withSuccessHandler(() => google.script.host.close())
          .withFailureHandler(err => {
            document.getElementById('result').textContent = err.message;
            button.disabled = false;
          }).authenticate(f.origin.value, f.email.value, f.password.value, f.register.checked);
        return false;
      }
    </script>`).setWidth(410).setHeight(310);
  SpreadsheetApp.getUi().showModalDialog(html, 'Подключение к CashCraft');
}

function authenticate(origin, email, password, register) {
  origin = String(origin).trim().replace(/\/+$/, '');
  if (!/^https:\/\/[a-z\d.-]+(:\d{1,5})?$/i.test(origin)) {
    throw new Error('Укажите HTTPS-адрес без пути, логина и пароля.');
  }
  const body = {email: String(email).trim(), password: password};
  const result = request_(origin, register ? '/auth/register' : '/auth/login', '', body);
  if (!result.access_token) throw new Error('API не вернул токен.');
  PropertiesService.getUserProperties().setProperties({origin: origin, jwt: result.access_token});
}

function disconnect() {
  const props = PropertiesService.getUserProperties();
  props.deleteProperty('jwt');
  props.deleteProperty('origin');
  ScriptApp.getProjectTriggers().filter(t => t.getHandlerFunction() === 'edited_')
    .forEach(t => ScriptApp.deleteTrigger(t));
}

function request_(origin, path, token, body) {
  const options = {method: body ? 'post' : 'get', followRedirects: false, muteHttpExceptions: true};
  if (token) options.headers = {Authorization: 'Bearer ' + token};
  if (body) {
    options.contentType = 'application/json';
    options.payload = JSON.stringify(body);
  }
  const response = UrlFetchApp.fetch(origin + path, options);
  const status = response.getResponseCode();
  if (status < 200 || status >= 300) {
    let message = 'Ошибка Gateway';
    try {
      const parsed = JSON.parse(response.getContentText());
      message = parsed.error.message || message;
    } catch (_) {}
    const error = new Error('HTTP ' + status + ' — ' + message);
    error.httpStatus = status;
    throw error;
  }
  return JSON.parse(response.getContentText() || '{}');
}

function session_() {
  const props = PropertiesService.getUserProperties().getProperties();
  if (!props.origin || !props.jwt) throw new Error('Сначала выберите «CashCraft → Подключиться».');
  return props;
}

function date_(value, book) {
  if (value instanceof Date && !isNaN(value)) {
    return Utilities.formatDate(value, book.getSpreadsheetTimeZone(), 'yyyy-MM-dd');
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(String(value))) return String(value);
  throw new Error('Введите дату в формате ГГГГ-ММ-ДД.');
}

function cents_(value) {
  if (typeof value !== 'number' || !(value > 0)) throw new Error('Сумма должна быть положительным числом.');
  const cents = Math.round(value * 100);
  if (!Number.isSafeInteger(cents) || cents / 100 !== value) throw new Error('Укажите сумму с точностью до копейки.');
  return cents;
}

function sendRow() {
  const range = SpreadsheetApp.getActiveRange();
  if (range.getNumRows() !== 1) throw new Error('Выберите одну строку.');
  submit_(range.getSheet(), range.getRow());
}

function submit_(sheet, row) {
  const name = sheet.getName();
  if (row < 2 || (name !== 'Траты' && name !== 'Бюджеты')) throw new Error('Выберите строку данных на листе «Траты» или «Бюджеты».');
  const tx = name === 'Траты';
  const lock = LockService.getDocumentLock();
  lock.waitLock(10000);
  try {
    const session = session_();
    const status = sheet.getRange(row, tx ? 5 : 3);
    const previous = String(status.getValue());
    if (tx && /^(ID |Сверьте|Отправляется)/.test(previous)) return;
    const values = sheet.getRange(row, 1, 1, tx ? 4 : 2).getValues()[0];
    const category = String(values[tx ? 1 : 0]).trim();
    if (!category) throw new Error('Укажите категорию.');
    const body = tx ? {
      date: date_(values[0], sheet.getParent()), category: category,
      amount_cents: cents_(values[2]), description: String(values[3] || '')
    } : {category: category, limit_cents: cents_(values[1])};
    status.setValue('Отправляется…');
    SpreadsheetApp.flush();
    try {
      const saved = request_(session.origin, tx ? '/api/transactions' : '/api/budgets', session.jwt, body);
      status.setValue(tx ? 'ID ' + saved.id : 'Сохранён');
    } catch (error) {
      const rejected = error.httpStatus >= 400 && error.httpStatus < 500;
      status.setValue(tx && !rejected ? 'Сверьте запись с API перед повтором' : 'Ошибка: ' + error.message);
      throw error;
    }
  } finally {
    lock.releaseLock();
  }
}

function refreshReport() {
  const session = session_();
  const book = SpreadsheetApp.getActive();
  const sheet = book.getSheetByName('Отчёт');
  const values = sheet.getRange('A4:B4').getValues()[0];
  const query = '?from=' + date_(values[0], book) + '&to=' + date_(values[1], book);
  const data = request_(session.origin, '/api/reports/summary' + query, session.jwt);
  const rows = data.categories.map(item => {
    // Google Sheets interprets text starting with "=" as a formula.
    const category = item.category.startsWith('=') ? "'" + item.category : item.category;
    return [category, item.spent_cents / 100, item.limit_cents ? item.limit_cents / 100 : '',
      item.limit_cents ? item.budget_percent / 100 : ''];
  });
  const oldRows = Math.max(0, sheet.getLastRow() - 7);
  if (rows.length) {
    const extra = rows.length + 7 - sheet.getMaxRows();
    if (extra > 0) sheet.insertRowsAfter(sheet.getMaxRows(), extra);
    sheet.getRange(8, 1, rows.length, 4).setValues(rows);
    sheet.getRange(8, 2, rows.length, 2).setNumberFormat('#,##0.00');
    sheet.getRange(8, 4, rows.length, 1).setNumberFormat('0.0%');
  }
  if (oldRows > rows.length) sheet.getRange(8 + rows.length, 1, oldRows - rows.length, 4).clearContent();
  sheet.getRange('C4').setValue(data.total_cents / 100);
  sheet.getRange('A6').setValue('Из API · ' + Utilities.formatDate(new Date(), book.getSpreadsheetTimeZone(), 'yyyy-MM-dd HH:mm'));
  book.setActiveSheet(sheet);
}

function enableEditTrigger() {
  session_();
  const email = Session.getEffectiveUser().getEmail();
  if (!email) throw new Error('Google скрыл ваш email. Используйте меню «Отправить строку».');
  if (!ScriptApp.getProjectTriggers().some(t => t.getHandlerFunction() === 'edited_')) {
    ScriptApp.newTrigger('edited_').forSpreadsheet(SpreadsheetApp.getActive()).onEdit().create();
  }
}

function edited_(event) {
  // An installable trigger runs as its owner. Only handle that user's own edits.
  const owner = Session.getEffectiveUser().getEmail();
  if (!owner || !event.user || event.user.getEmail() !== owner) return;
  const range = event.range;
  if (range.getNumRows() !== 1 || range.getNumColumns() !== 1 || event.oldValue ||
      String(event.value || '').trim().toLowerCase() !== 'отправить') return;
  const sheet = range.getSheet();
  const column = {'Траты': 5, 'Бюджеты': 3}[sheet.getName()];
  if (range.getColumn() === column && range.getRow() > 1) submit_(sheet, range.getRow());
}
